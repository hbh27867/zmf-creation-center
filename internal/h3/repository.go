package h3

// Repository is the storage boundary for clips. The integrator supplies the
// SQLite adapter; Create must enforce ID uniqueness atomically so a process
// restart cannot turn an interrupted submission into a second paid request.
type Repository interface {
	Create(clip Clip) error
	Get(id string) (Clip, error)
	Update(clip Clip) error
	ListBySeries(seriesID string) ([]Clip, error)
	RecoverSubmitting() (int, error)
}
