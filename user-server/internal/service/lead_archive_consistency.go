package service

func leadArchiveAllowed(candidate, degraded bool) bool { //nolint:unused
	return !candidate && !degraded
}

func leadArchiveTimestamp(archivedSuccessfully bool) bool { //nolint:unused
	return archivedSuccessfully
}
