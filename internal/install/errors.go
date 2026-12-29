package install

import (
	"fmt"

	"github.com/rigerc/packdex/internal/model"
)

func fail(code model.Code, hint string, cause error, format string, args ...any) error {
	return &model.Error{Code: code, Message: fmt.Sprintf(format, args...), Hint: hint, Entries: nil, Err: cause}
}

// ioFail reports a file system failure, naming the usual cause on Windows.
func ioFail(cause error, format string, args ...any) error {
	hint := "Check the folder's permissions and free space, then run the command again"
	if isSharingViolation(cause) {
		hint = "Stop the server or game first: it holds this file open"
	}
	return fail(model.CodeInternal, hint, cause, format, args...)
}
