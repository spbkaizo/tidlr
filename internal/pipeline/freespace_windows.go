package pipeline

// freeBytes is not implemented on Windows; the free-space guard is skipped.
func freeBytes(dir string) (free uint64, ok bool) { return 0, false }
