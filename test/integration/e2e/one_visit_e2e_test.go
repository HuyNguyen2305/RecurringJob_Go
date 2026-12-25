package e2e_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"gorm.io/gorm"

	"recurringjob/internal/common/auth"
	"recurringjob/internal/common/civil"
	"recurringjob/test/helpers"
)

// visits drives moves in a tenant; days are counted from today.
type visits struct {
	client
	db     *gorm.DB
	schema string
}

func ahead(n int) string { return civil.Format(civil.AddDays(civil.Today(), n)) }

func newVisits(t *testing.T, oneAtATime bool) visits {
	t.Helper()
	c, db, schema := newClient(t)
	c.put("/settings", fmt.Sprintf(`{"timezone":"UTC","oneVisitAtATime":%v}`, oneAtATime)).expect(t, 200)
	return visits{client: c, db: db, schema: schema}
}

func (v visits) job(t *testing.T, day int, start string, minutes int) string {
	t.Helper()
	return v.post("/jobs", fmt.Sprintf(`{"date":%q,"startTime":%q,"lengthMinutes":%d}`, ahead(day), start, minutes)).
		expect(t, 200).obj()["id"].(string)
}

func (v visits) weekly(t *testing.T, day int, start string) string {
	t.Helper()
	rule := jsonRule(civil.AddDays(civil.Today(), day).Weekday())
	return v.post("/jobs", fmt.Sprintf(`{"date":%q,"startTime":%q,"recurrence":%s}`, ahead(day), start, rule)).
		expect(t, 200).obj()["id"].(string)
}

func (v visits) set(t *testing.T, job string, day int, status string) {
	t.Helper()
	v.patch("/jobs/"+job+"/occurrences/"+ahead(day), fmt.Sprintf(`{"status":%q}`, status)).expect(t, 200)
}

func (v visits) move(job string, from, to int) resp {
	return v.patch("/jobs/"+job+"/occurrences/"+ahead(from), fmt.Sprintf(`{"status":"rescheduled","rescheduledTo":%q}`, ahead(to)))
}

func TestE2EOneVisitAtATimeSetting(t *testing.T) {
	c, _, _ := newClient(t)
	is := func(want bool) {
		t.Helper()
		if got := c.get("/settings").expect(t, 200); got.obj()["oneVisitAtATime"] != want {
			t.Fatalf("want %v: %s", want, got.raw)
		}
	}
	is(false)
	if on := c.put("/settings", `{"timezone":"UTC","oneVisitAtATime":true}`).expect(t, 200); on.obj()["oneVisitAtATime"] != true {
		t.Fatalf("not returned: %s", on.raw)
	}
	is(true)
	c.put("/settings", `{"timezone":"Asia/Tokyo"}`).expect(t, 200) // left out: unchanged
	is(true)
	c.put("/settings", `{"timezone":"Mars/Base","oneVisitAtATime":false}`).expect(t, 400) // refused as a whole
	is(true)
	c.post("/jobs", `{"date":"2026-10-02"}`).expect(t, 200)
	c.put("/settings", `{"timezone":"Asia/Tokyo","oneVisitAtATime":false}`).expect(t, 200) // may change with jobs
	is(false)
}

func TestE2EAMoveOntoATakenTimeIsRefused(t *testing.T) {
	refused := func(t *testing.T, v visits, r resp, other, when string) {
		t.Helper()
		r.expect(t, 409).envelope(t)
		if msg, _ := r.body["message"].(string); !strings.Contains(msg, when) || !strings.Contains(msg, other) {
			t.Fatalf("message %q, want %q and job %s", msg, when, other)
		}
	}

	t.Run("a one-off, and nothing changes", func(t *testing.T) {
		v := newVisits(t, true)
		other := v.job(t, 5, "09:30", 45)
		job := v.job(t, 1, "09:00", 60)
		inv := v.post("/jobs/"+job+"/occurrences/"+ahead(1)+"/invoice", draftBody).expect(t, 200).obj()["id"].(string)
		wo := workOrderIn(t, v.client, job, ahead(1), "scheduled")

		refused(t, v, v.move(job, 1, 5), other, ahead(5)+" from 09:30 to 10:15")
		ctx := auth.WithTenantSchema(t.Context(), v.schema)
		if n := helpers.CountOccurrences(t, ctx, v.db, job); n != 0 {
			t.Fatalf("%d occurrence rows were written", n)
		}
		if workOrderDate(t, v.client, wo) != ahead(1) {
			t.Fatal("the work order moved")
		}
		if n := helpers.Scalar(t, ctx, v.db, `SELECT count(*) FROM customer_documents WHERE id = ? AND occurrence_date = ?`, inv, ahead(1)); n != 1 {
			t.Fatal("the invoice moved")
		}
		v.move(job, 1, 6).expect(t, 200) // another day is fine
	})

	t.Run("a confirmed one, and a later date of a recurring job", func(t *testing.T) {
		v := newVisits(t, true)
		weekly := v.weekly(t, 3, "09:00")
		v.set(t, weekly, 3, "confirmed")
		job := v.job(t, 1, "09:00", 60)
		refused(t, v, v.move(job, 1, 3), weekly, ahead(3)+" from 09:00 to 10:00")
		refused(t, v, v.move(job, 1, 10), weekly, ahead(10)+" from 09:00 to 10:00")
	})

	t.Run("a visit that was itself moved there", func(t *testing.T) {
		v := newVisits(t, true)
		other, job := v.job(t, 2, "09:00", 60), v.job(t, 1, "09:00", 60)
		v.move(other, 2, 8).expect(t, 200)
		refused(t, v, v.move(job, 1, 8), other, ahead(8))
		v.move(job, 1, 2).expect(t, 200) // the day it left is free
	})

	t.Run("a completed one", func(t *testing.T) {
		v := newVisits(t, true)
		other, job := v.job(t, 0, "09:00", 60), v.job(t, -1, "09:00", 60)
		v.set(t, other, 0, "completed")
		refused(t, v, v.move(job, -1, 0), other, ahead(0))
	})

	t.Run("one running past midnight, either way round", func(t *testing.T) {
		v := newVisits(t, true)
		late := v.job(t, 5, "23:00", 120)
		early := v.job(t, 1, "00:30", 60)
		refused(t, v, v.move(early, 1, 6), late, ahead(5)+" from 23:00 to 01:00")

		v = newVisits(t, true)
		early = v.job(t, 6, "00:30", 60)
		late = v.job(t, 1, "23:00", 120)
		refused(t, v, v.move(late, 1, 5), early, ahead(6)+" from 00:30 to 01:30")
	})
}

func TestE2EMovesThatStayAllowed(t *testing.T) {
	t.Run("touching visits", func(t *testing.T) {
		v := newVisits(t, true)
		v.job(t, 5, "08:00", 60)
		v.job(t, 5, "10:00", 60)
		v.move(v.job(t, 1, "09:00", 60), 1, 5).expect(t, 200)
	})

	t.Run("a canceled visit's time", func(t *testing.T) {
		v := newVisits(t, true)
		v.set(t, v.job(t, 5, "09:00", 60), 5, "canceled")
		v.move(v.job(t, 1, "09:00", 60), 1, 5).expect(t, 200)
	})

	t.Run("dates of a series that was terminated", func(t *testing.T) {
		v := newVisits(t, true)
		v.set(t, v.weekly(t, 3, "09:00"), 3, "terminate_service")
		v.move(v.job(t, 1, "09:00", 60), 1, 3).expect(t, 200)
		v.move(v.job(t, 2, "09:00", 60), 2, 10).expect(t, 200)
	})

	t.Run("a stored visit on a date its changed series no longer has", func(t *testing.T) {
		v := newVisits(t, true)
		weekly := v.weekly(t, 3, "09:00")
		v.set(t, weekly, 3, "confirmed")
		ctx := auth.WithTenantSchema(t.Context(), v.schema)
		helpers.MustTx(t, ctx, v.db, func(tx *gorm.DB) error {
			return tx.Exec(`UPDATE jobs SET date = ? WHERE id = ?`, ahead(17), weekly).Error
		})
		v.move(v.job(t, 1, "09:00", 60), 1, 3).expect(t, 200)
	})

	t.Run("the setting is off", func(t *testing.T) {
		v := newVisits(t, false)
		v.job(t, 5, "09:00", 60)
		v.move(v.job(t, 1, "09:00", 60), 1, 5).expect(t, 200)
	})

	t.Run("another business's visit", func(t *testing.T) {
		a := newVisits(t, true)
		a.job(t, 5, "09:00", 60)
		b := newVisits(t, true)
		b.move(b.job(t, 1, "09:00", 60), 1, 5).expect(t, 200)
	})
}

func TestE2ETwoMovesOntoOneTimeAtOnce(t *testing.T) {
	v := newVisits(t, true)
	for round := range 10 {
		from, to := 1+3*round, 40+round // the losers of a round stay on their days
		jobs := []string{v.job(t, from, "09:00", 60), v.job(t, from+1, "09:30", 60), v.job(t, from+2, "09:45", 60)}
		codes := make([]int, len(jobs))
		var wg sync.WaitGroup
		for i, job := range jobs {
			wg.Go(func() { codes[i] = v.move(job, from+i, to).code })
		}
		wg.Wait()
		won := 0
		for _, code := range codes {
			switch code {
			case 200:
				won++
			case 409:
			default:
				t.Fatalf("round %d: codes %v", round, codes)
			}
		}
		if won != 1 {
			t.Fatalf("round %d: codes %v, want exactly one 200", round, codes)
		}
	}
}
