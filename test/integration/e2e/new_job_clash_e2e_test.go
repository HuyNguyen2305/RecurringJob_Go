package e2e_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"recurringjob/internal/common/auth"
	"recurringjob/internal/common/civil"
	"recurringjob/test/helpers"
)

// newJob is the body of a new job; extra is added to it, starting with a comma.
func newJob(day int, start string, minutes int, extra string) string {
	return fmt.Sprintf(`{"date":%q,"startTime":%q,"lengthMinutes":%d%s}`, ahead(day), start, minutes, extra)
}

func everyWeek(day int) string {
	return `,"recurrence":` + jsonRule(civil.AddDays(civil.Today(), day).Weekday())
}

const anyway = `,"allowClashes":true`

func (v visits) countJobs(t *testing.T) int64 {
	t.Helper()
	return helpers.Scalar(t, auth.WithTenantSchema(t.Context(), v.schema), v.db, `SELECT count(*) FROM jobs`)
}

func (v visits) refuses(t *testing.T, body string, want ...string) {
	t.Helper()
	before := v.countJobs(t)
	r := v.post("/jobs", body).expect(t, 409)
	r.envelope(t)
	for _, w := range want {
		if msg, _ := r.body["message"].(string); !strings.Contains(msg, w) {
			t.Fatalf("message %q, want %q", msg, w)
		}
	}
	if after := v.countJobs(t); after != before {
		t.Fatalf("jobs went from %d to %d", before, after)
	}
}

func TestE2EANewJobOnATakenTimeIsRefused(t *testing.T) {
	t.Run("a one-off, whatever the flag", func(t *testing.T) {
		v := newVisits(t, true)
		other := v.job(t, 5, "09:30", 45)
		v.refuses(t, newJob(5, "09:00", 60, ""), "another visit is booked on "+ahead(5)+" from 09:30 to 10:15", other)
		v.refuses(t, newJob(5, "09:00", 60, anyway), other)
	})

	t.Run("the first visit of a series, whatever the flag", func(t *testing.T) {
		v := newVisits(t, true)
		other := v.job(t, 5, "09:30", 45)
		v.refuses(t, newJob(5, "09:00", 60, everyWeek(5)), "another visit is booked on "+ahead(5), other)
		v.refuses(t, newJob(5, "09:00", 60, everyWeek(5)+anyway), other)
	})

	t.Run("later visits of a series, unless staff want it anyway", func(t *testing.T) {
		v := newVisits(t, true)
		v.job(t, 12, "09:30", 45)
		v.job(t, 26, "08:30", 45)
		body := func(extra string) string { return newJob(5, "09:00", 60, everyWeek(5)+extra) }
		v.refuses(t, body(""), ahead(12)+", "+ahead(26), "(2 in the coming year)", "allowClashes")
		v.post("/jobs", body(anyway)).expect(t, 200)
	})

	t.Run("only the first five dates are named", func(t *testing.T) {
		v := newVisits(t, true)
		v.weekly(t, 12, "09:00")
		v.refuses(t, newJob(5, "09:00", 60, everyWeek(5)), ahead(12)+", "+ahead(19)+", "+ahead(26)+", "+ahead(33)+", "+ahead(40)+", ...")
	})

	t.Run("a visit running past midnight, either way round", func(t *testing.T) {
		v := newVisits(t, true)
		late := v.job(t, 5, "23:00", 120)
		v.refuses(t, newJob(6, "00:30", 60, ""), ahead(5)+" from 23:00 to 01:00", late)
		early := v.job(t, 9, "00:30", 60)
		v.refuses(t, newJob(8, "23:00", 120, ""), early)
	})

	t.Run("an estimate stays unapproved", func(t *testing.T) {
		v := newVisits(t, true)
		other := v.job(t, 5, "09:30", 45)
		id := v.post("/estimates", draftBody).expect(t, 200).obj()["id"].(string)
		approve := func(body string) resp { return v.post("/estimates/"+id+"/approve", body) }
		if r := approve(newJob(5, "09:00", 60, "")).expect(t, 409); !strings.Contains(r.raw, other) {
			t.Fatalf("message: %s", r.raw)
		}
		if est := v.get("/estimates/"+id).expect(t, 200).obj(); est["status"] != "draft" || est["jobId"] != nil || v.countJobs(t) != 1 {
			t.Fatalf("estimate %v, %d jobs", est, v.countJobs(t))
		}
		v.job(t, 13, "09:30", 45)
		approve(newJob(6, "09:00", 60, everyWeek(6))).expect(t, 409)
		approve(newJob(6, "09:00", 60, everyWeek(6)+anyway)).expect(t, 200)
	})
}

func TestE2ENewJobsThatStayAllowed(t *testing.T) {
	v := newVisits(t, true)
	v.job(t, 5, "09:00", 60)
	v.job(t, 5, "10:00", 60) // touching
	v.set(t, v.job(t, 6, "09:00", 60), 6, "canceled")
	v.job(t, 6, "09:00", 60)
	v.job(t, -3, "09:00", 60) // past jobs can still be entered
	v.job(t, -3, "09:00", 60)
	v.weekly(t, -3, "15:00") // begun in the past: its next visits count as later ones
	v.refuses(t, newJob(-3, "15:00", 60, everyWeek(-3)), ahead(4), "allowClashes")
	v.post("/jobs", newJob(-3, "15:00", 60, everyWeek(-3)+anyway)).expect(t, 200)

	off := newVisits(t, false)
	off.job(t, 5, "09:00", 60)
	off.job(t, 5, "09:00", 60)
}

func TestE2ENewJobsAndMovesOntoOneTimeAtOnce(t *testing.T) {
	v := newVisits(t, true)
	for round := range 10 {
		from, to := 1+round, 40+round
		mover := v.job(t, from, "09:30", 60)
		calls := []func() resp{
			func() resp { return v.post("/jobs", newJob(to, "09:00", 60, "")) },
			func() resp { return v.post("/jobs", newJob(to, "09:45", 60, "")) },
			func() resp { return v.move(mover, from, to) },
		}
		codes := make([]int, len(calls))
		var wg sync.WaitGroup
		for i, call := range calls {
			wg.Go(func() { codes[i] = call().code })
		}
		wg.Wait()
		won := 0
		for _, code := range codes {
			if code == 200 {
				won++
			} else if code != 409 {
				t.Fatalf("round %d: codes %v", round, codes)
			}
		}
		if won != 1 {
			t.Fatalf("round %d: codes %v, want exactly one 200", round, codes)
		}
	}
}
