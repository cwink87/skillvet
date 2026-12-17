// Package skill validates Agent Skills directories against the agentskills.io specification.
package skill

// Finding is a single validation error or warning with a stable code and human-readable message.
type Finding struct {
	Code    string
	Message string
}

// Result is the outcome of validating one skill directory path.
type Result struct {
	Path      string
	Valid     bool
	Errors    []Finding
	Warnings  []Finding
	IOFailure bool
}

func (r *Result) addError(code, message string) {
	r.Errors = append(r.Errors, Finding{Code: code, Message: message})
}

func (r *Result) addWarning(code, message string) {
	r.Warnings = append(r.Warnings, Finding{Code: code, Message: message})
}

func (r *Result) finalize() {
	r.Valid = len(r.Errors) == 0 && !r.IOFailure
}
