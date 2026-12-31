package model

import (
	"errors"
	"strconv"
)

// Code is a stable, machine-readable error or warning identifier.
type Code string

// Error codes. internal/cli alone maps them to exit codes (SPEC section 8).
const (
	CodeInternal          Code = "internal"           // exit 1
	CodeUsage             Code = "usage"              // exit 2
	CodePackAmbiguous     Code = "pack_ambiguous"     // exit 2
	CodePackNotFound      Code = "pack_not_found"     // exit 3
	CodeManifestInvalid   Code = "manifest_invalid"   // exit 3
	CodeLockInvalid       Code = "lock_invalid"       // exit 3
	CodeLockStale         Code = "lock_stale"         // exit 3
	CodeFormatTooNew      Code = "format_too_new"     // exit 3
	CodeStateInvalid      Code = "state_invalid"      // exit 3
	CodeImportInvalid     Code = "import_invalid"     // exit 3
	CodeNoVersion         Code = "no_version"         // exit 4
	CodeConflict          Code = "conflict"           // exit 4
	CodeAmbiguous         Code = "ambiguous"          // exit 4
	CodeNotFound          Code = "not_found"          // exit 4
	CodeLoaderUnsatisfied Code = "loader_unsatisfied" // exit 4
	CodeNetwork           Code = "network"            // exit 5
	CodePlatform          Code = "platform"           // exit 5
	CodeUnauthorized      Code = "unauthorized"       // exit 5
	CodeRateLimited       Code = "rate_limited"       // exit 5
	CodeKeyMissing        Code = "key_missing"        // exit 5
	CodeManualDownload    Code = "manual_download"    // exit 5
	CodeIntegrity         Code = "integrity"          // exit 6
	CodeUnsafePath        Code = "unsafe_path"        // exit 6
	CodeBundleBlocked     Code = "bundle_blocked"     // exit 7
	CodeStrict            Code = "strict"             // exit 7
	CodeUpdatesFound      Code = "updates_available"  // exit 7
	CodeEULA              Code = "eula_not_accepted"  // exit 7
	CodeServerFailed      Code = "server_failed"      // exit 8
	CodeGameFailed        Code = "game_failed"        // exit 8
	CodeJavaMissing       Code = "java_missing"       // exit 1
	CodeKeyring           Code = "keyring"            // exit 1
	CodeCancelled         Code = "cancelled"          // exit 1
)

// Error is the one structured error type shared by every package. Message and
// Hint must never contain credentials.
type Error struct {
	Code    Code
	Message string
	Hint    string
	Entries []string
	Err     error
}

// Error implements error.
func (e *Error) Error() string {
	if e.Err != nil {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Message
}

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.Err }

// JoinErrors returns nil for no errors and the error itself for one. Several
// become one error with the code of the first, which lists each message. nil
// elements are skipped. what completes "3 ...".
func JoinErrors(errs []error, what, hint string) error {
	var first error
	var entries []string
	for _, err := range errs {
		if err == nil {
			continue
		}
		if first == nil {
			first = err
		}
		entries = append(entries, err.Error())
	}
	if len(entries) < 2 {
		return first
	}
	return &Error{Code: CodeOf(first), Message: strconv.Itoa(len(entries)) + " " + what, Hint: hint, Entries: entries, Err: nil}
}

// CodeOf returns the code of the first *Error in err's chain, or CodeInternal.
func CodeOf(err error) Code {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return CodeInternal
}

// Warning is a non-fatal finding. Codes are stable; messages are not.
type Warning struct {
	Code    Code     `json:"code"`
	Message string   `json:"message"`
	Entries []string `json:"entries,omitempty"`
}
