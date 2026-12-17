package api

// JobState is the lifecycle state of a job.
type JobState string

const (
	JobQueued    JobState = "queued"
	JobAssigned  JobState = "assigned"
	JobRunning   JobState = "running"
	JobSucceeded JobState = "succeeded"
	JobFailed    JobState = "failed"
	JobCancelled JobState = "cancelled"
	JobTimedOut  JobState = "timed_out"
	// JobLost marks a job whose device disappeared too often to keep retrying.
	JobLost JobState = "lost"
)

// Terminal reports whether no further transition is possible.
func (s JobState) Terminal() bool {
	switch s {
	case JobSucceeded, JobFailed, JobCancelled, JobTimedOut, JobLost:
		return true
	}
	return false
}

var transitions = map[JobState][]JobState{
	JobQueued:   {JobAssigned, JobCancelled},
	JobAssigned: {JobRunning, JobQueued, JobCancelled, JobFailed, JobLost},
	JobRunning:  {JobSucceeded, JobFailed, JobTimedOut, JobQueued, JobCancelled, JobLost},
}

// ValidTransition reports whether a job may move from one state to another.
func ValidTransition(from, to JobState) bool {
	for _, s := range transitions[from] {
		if s == to {
			return true
		}
	}
	return false
}
