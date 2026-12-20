package engine

import (
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// FlowEvidenceBook measures the entries of development, testing and review finished in the period by
// the evidence book (decision 94): Recorded are the entries the book judged; Unrecorded, the entries of
// testing and review before it or with it off ("sem registro"), counted only by what they already had.
type FlowEvidenceBook struct {
	Recorded   FlowBookFigures `json:"recorded"`
	Unrecorded FlowBookFigures `json:"unrecorded"`
}

// FlowBookFigures, by stage: Entries, the proofs Created (executed), Cited (proofs of the book relied
// on instead of produced again), Gates (criteria covered by an official check of the commit), Fell (by
// reason, when the entry started) and Contested; per entry, Created and Cited. Published are the
// approved reviews and Uncovered the criteria they left without a valid proof (what the PR carries).
// The minutes of the agent are the median of each stage.
type FlowBookFigures struct {
	Entries            map[core.Stage]int      `json:"entries"`
	Created            map[core.Stage]int      `json:"created"`
	Cited              map[core.Stage]int      `json:"cited"`
	Gates              map[core.Stage]int      `json:"gates"`
	Fell               map[core.Stage]int      `json:"fell"`
	FellBy             map[string]int          `json:"fell_by"`
	Contested          int                     `json:"contested"`
	CreatedPerEntry    map[core.Stage]*float64 `json:"created_per_entry"`
	CitedPerEntry      map[core.Stage]*float64 `json:"cited_per_entry"`
	Published          int                     `json:"published"`
	Uncovered          int                     `json:"uncovered"`
	AgentMinutesMedian map[core.Stage]*float64 `json:"agent_minutes_median"`
}

func flowEvidenceBook(runsOf map[string][]core.Run, within func(time.Time) bool) FlowEvidenceBook {
	out := FlowEvidenceBook{}
	figures := map[bool]*FlowBookFigures{true: &out.Recorded, false: &out.Unrecorded}
	minutes := map[bool]map[core.Stage][]float64{true: {}, false: {}}
	for _, f := range figures {
		f.Entries, f.Created, f.Cited, f.Gates, f.Fell = map[core.Stage]int{}, map[core.Stage]int{}, map[core.Stage]int{}, map[core.Stage]int{}, map[core.Stage]int{}
		f.FellBy, f.CreatedPerEntry, f.CitedPerEntry, f.AgentMinutesMedian = map[string]int{}, map[core.Stage]*float64{}, map[core.Stage]*float64{}, map[core.Stage]*float64{}
	}
	stages := []core.Stage{core.Development, core.Testing, core.Review}
	for _, runs := range runsOf {
		for _, r := range runs {
			if r.Report == nil || r.Status == "running" || r.ChecksOnly || (r.Stage != core.Development && r.Stage != core.Testing && r.Stage != core.Review) {
				continue
			}
			finished, err := parseTime(r.FinishedAt)
			if err != nil || !within(finished) {
				continue
			}
			b := r.Book
			if b == nil && r.Stage == core.Development {
				// Development before the book is not an entry to compare: it never proved by the book.
				continue
			}
			f := figures[b != nil]
			f.Entries[r.Stage]++
			if r.Times.AgentMS > 0 {
				minutes[b != nil][r.Stage] = append(minutes[b != nil][r.Stage], float64(r.Times.AgentMS)/60000)
			}
			if b == nil {
				continue
			}
			f.Created[r.Stage] += b.Created
			f.Cited[r.Stage] += b.Cited
			f.Gates[r.Stage] += b.Gates
			f.Fell[r.Stage] += b.Fell
			for why, n := range b.FellBy {
				f.FellBy[why] += n
			}
			f.Contested += b.Contested
			if r.Stage == core.Review && r.Status == "passed" {
				f.Published++
				f.Uncovered += len(b.Uncovered)
			}
		}
	}
	for recorded, f := range figures {
		for _, stage := range stages {
			if n := f.Entries[stage]; n > 0 && recorded {
				f.CreatedPerEntry[stage], f.CitedPerEntry[stage] = ratio(float64(f.Created[stage]), float64(n)), ratio(float64(f.Cited[stage]), float64(n))
			}
		}
		for _, stage := range []core.Stage{core.Testing, core.Review} {
			f.AgentMinutesMedian[stage] = median(minutes[recorded][stage])
		}
	}
	return out
}
