package platform

// Launch travels over an inherited anonymous pipe. Closing the pipe requests a clean exit.
type Launch struct {
	ID, Generation, Secret, DatabaseKey string
	Collect                             bool
}
