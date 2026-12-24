package record

import (
	"sync"
	"time"
)

// Scheduler runs record updates after Claude's turns, as the floatterm did: a
// turn's update starts after settle (Stop can come before the last reply is in
// the transcript), one per tab at a time, and turns that end during a run give
// exactly one more run afterwards, on the latest of them.
type Scheduler struct {
	// MayWrite says whether a run may still write its record: its tab is still
	// open and still has the job's note. Checked before a run starts and before
	// Update writes. Nil means always.
	MayWrite func(Job) bool

	settle time.Duration
	run    func(Job) error

	mu   sync.Mutex
	tabs map[string]*tabRuns
}

// tabRuns is where one tab's updates are: settling (timer), running, and
// whether another turn ended meanwhile (again). job is the latest turn's.
type tabRuns struct {
	job     Job
	timer   *time.Timer
	running bool
	again   bool
}

// NewScheduler is a Scheduler calling run for each update, usually through
// Update. run's error is the caller's to log.
func NewScheduler(settle time.Duration, run func(Job) error) *Scheduler {
	return &Scheduler{settle: settle, run: run, tabs: map[string]*tabRuns{}}
}

// Stop is a turn of the job's tab ending. It never waits on a run.
func (s *Scheduler) Stop(j Job) { s.queue(j, false) }

// Now is an update asked for by hand: it starts straight away rather than
// after settle, or right after a run going now. It never waits on a run.
func (s *Scheduler) Now(j Job) { s.queue(j, true) }

func (s *Scheduler) queue(j Job, now bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tabs[j.Tab]
	if t == nil {
		t = &tabRuns{}
		s.tabs[j.Tab] = t
	}
	// One the user asked for that hasn't started stays asked for, whichever
	// turn it's then for.
	j.Asked = j.Asked || (t.timer != nil || t.again) && t.job.Asked
	t.job = j
	wait := s.settle
	if now {
		wait = 0
	}
	switch {
	case t.running:
		t.again = true
	case t.timer == nil:
		t.timer = time.AfterFunc(wait, func() { s.runs(j.Tab, t) })
	case now && t.timer.Stop():
		// Settling: started now instead, on this job.
		t.timer = time.AfterFunc(0, func() { s.runs(j.Tab, t) })
	}
	// Settling already: the run will take this job.
}

// Pending says whether the tab has an update still to start: one settling,
// or one more after the run going now.
func (s *Scheduler) Pending(tab string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tabs[tab]
	return t != nil && (t.timer != nil || t.again)
}

// Running says whether an update of the tab's is going now.
func (s *Scheduler) Running(tab string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tabs[tab]
	return t != nil && t.running
}

// DropUnasked drops every update still to start that the user didn't ask for.
// One going now isn't ended: its Permit does that.
func (s *Scheduler) DropUnasked() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for tab, t := range s.tabs {
		if t.job.Asked {
			continue
		}
		t.again = false
		if t.timer != nil {
			t.timer.Stop()
			delete(s.tabs, tab)
		}
	}
}

// Forget drops the tab's updates: one still settling never starts, and a run
// going now isn't followed by another. For a tab that closed.
func (s *Scheduler) Forget(tab string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t := s.tabs[tab]; t != nil {
		if t.timer != nil {
			t.timer.Stop()
		}
		delete(s.tabs, tab)
	}
}

// runs is the tab's updates once it has settled: the latest job, then one more
// while another turn ended during the last.
func (s *Scheduler) runs(tab string, t *tabRuns) {
	s.mu.Lock()
	if s.tabs[tab] != t {
		s.mu.Unlock()
		return
	}
	t.timer, t.running = nil, true
	for {
		j := t.job
		s.mu.Unlock()
		if s.mayWrite(j) {
			s.run(j)
		}
		s.mu.Lock()
		if s.tabs[tab] != t || !t.again {
			t.running = false
			s.mu.Unlock()
			return
		}
		t.again = false
	}
}

func (s *Scheduler) mayWrite(j Job) bool { return s.MayWrite == nil || s.MayWrite(j) }

// Update is one update of the job's record: Run, then Write if MayWrite still
// allows it. wrote says whether the record was written; v is the record either
// way when err is nil.
func (s *Scheduler) Update(j Job) (v any, wrote bool, err error) {
	v, err = Run(j)
	if err != nil {
		return nil, false, err
	}
	if !s.mayWrite(j) {
		return v, false, nil
	}
	if err := Write(j.NotePath, v); err != nil {
		return v, false, err
	}
	return v, true, nil
}
