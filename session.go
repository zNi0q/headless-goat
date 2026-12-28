package main

const (
	maxPageBytes = 20 << 20
	parallel     = 8
)

type Resource struct {
	URL    string
	Status int
	Size   int64
	Err    error
}

// netError is a failure to reach the server rather than a bug in the site,
// so it is never filed as an issue.
type netError struct{ err error }
func (e netError) Unwrap() error { return e.err }

func (r Resource) broken() bool { return r.Err != nil || r.Status >= 400 }