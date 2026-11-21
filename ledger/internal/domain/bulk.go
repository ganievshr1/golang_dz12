package domain

// Index — позиция элемента в исходном массиве, начиная с нуля.
type ImportError struct {
	Index int
	Error string
}

type ImportSummary struct {
	Accepted int64
	Rejected int64
	Errors   []ImportError
}
