package e2e_test

import (
	"fmt"
	"testing"

	"recurringjob/internal/common/auth"
	"recurringjob/test/helpers"
)

// held lists GET /visits as "date start-end" of the days from..to, with job ids replaced by names.
func (v visits) held(t *testing.T, from, to int, names map[string]string) string {
	t.Helper()
	r := v.get(fmt.Sprintf("/visits?from=%s&to=%s", ahead(from), ahead(to))).expect(t, 200)
	r.envelope(t)
	out := ""
	for _, it := range r.list() {
		m := it.(map[string]any)
		if len(m) != 3 {
			t.Fatalf("only the job id and the times are given out: %v", m)
		}
		out += fmt.Sprintf("%s %s %s;", names[m["jobId"].(string)], m["start"], m["end"])
	}
	return out
}

func TestE2EVisitsThatHoldATime(t *testing.T) {
	v := newVisits(t, false) // listed whatever the setting
	if got := v.held(t, 0, 30, nil); got != "" {
		t.Fatalf("no jobs: %q", got)
	}
	weekly, late, moved, canceled := v.weekly(t, 3, "09:00"), v.job(t, 4, "23:30", 60), v.job(t, 1, "08:00", 45), v.job(t, 6, "09:00", 60)
	v.set(t, canceled, 6, "canceled")
	v.move(moved, 1, 5).expect(t, 200)
	names := map[string]string{weekly: "weekly", late: "late", moved: "moved", canceled: "canceled"}

	want := fmt.Sprintf("weekly %[1]sT09:00:00 %[1]sT10:00:00;late %[2]sT23:30:00 %[3]sT00:30:00;moved %[3]sT08:00:00 %[3]sT08:45:00;weekly %[4]sT09:00:00 %[4]sT10:00:00;",
		ahead(3), ahead(4), ahead(5), ahead(10))
	if got := v.held(t, 0, 12, names); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	// One that runs past midnight still holds the morning of the next day.
	want = fmt.Sprintf("late %sT23:30:00 %sT00:30:00;moved %[2]sT08:00:00 %[2]sT08:45:00;", ahead(4), ahead(5))
	if got := v.held(t, 5, 5, names); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}

	other := newVisits(t, false)
	if got := other.held(t, 0, 12, nil); got != "" {
		t.Fatalf("another business sees %q", got)
	}
	for _, q := range []string{"", "?from=" + ahead(1), "?to=" + ahead(1), "?from=x&to=" + ahead(1),
		"?from=" + ahead(2) + "&to=" + ahead(1), "?from=" + ahead(0) + "&to=" + ahead(367)} {
		v.get("/visits"+q).expect(t, 400).envelope(t)
	}
	v.get("/visits?from="+ahead(0)+"&to="+ahead(366)).expect(t, 200)
}

// A series that leaves out the dates of a job that is gone must not stop everyone else's moves.
func TestE2EASeriesExceptingADeletedJobStillHoldsItsDates(t *testing.T) {
	v := newVisits(t, true)
	gone := v.job(t, 40, "09:00", 60)
	rule := fmt.Sprintf(`{"frequency":"daily","exceptType":"frequency","exceptJobId":%q}`, gone)
	v.post("/jobs", fmt.Sprintf(`{"date":%q,"startTime":"15:00","recurrence":%s}`, ahead(2), rule)).expect(t, 200)
	ctx := auth.WithTenantSchema(t.Context(), v.schema)
	helpers.Scalar(t, ctx, v.db, `DELETE FROM jobs WHERE id = ? RETURNING 1`, gone)

	v.move(v.job(t, 1, "09:00", 60), 1, 5).expect(t, 200)
	v.move(v.job(t, 1, "15:30", 60), 1, 5).expect(t, 409)
	v.get("/visits?from="+ahead(2)+"&to="+ahead(3)).expect(t, 200)
}
