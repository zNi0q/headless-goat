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