package runner

func infrastructure(err error) error {
	if err == nil {
		return nil
	}
	return &InfrastructureError{err}
}

// InfrastructureError is only produced by the controller when infrastructure failed
// before a product command ran. Command exit status alone is never infrastructure.
type InfrastructureError struct{ Err error }

func (e *InfrastructureError) Error() string { return e.Err.Error() }
func (e *InfrastructureError) Unwrap() error { return e.Err }
