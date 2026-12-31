package app

import (
	"context"
	"errors"
	"io"
	"strconv"

	"github.com/rigerc/packdex/internal/httpx"
	"github.com/rigerc/packdex/internal/model"
)

// serverSource is the java.Source of Mojang's data and the installer.Source of the
// loaders. It sends no
// credential and follows the https rules of downloads.
type serverSource struct{ client *httpx.Client }

func (s serverSource) Open(ctx context.Context, url string) (io.ReadCloser, error) {
	body, err := s.client.Stream(ctx, httpx.Request{
		Method: "", URL: url, Header: nil, Body: nil, Credential: nil, MaxBytes: 0,
	})
	var status *httpx.StatusError
	if errors.As(err, &status) {
		return nil, &model.Error{Code: model.CodePlatform, Message: "cannot download " + url, Hint: "", Entries: nil, Err: err}
	}
	return body, err
}

func (s serverSource) Get(ctx context.Context, url string, limit int64) ([]byte, error) {
	body, err := s.Open(ctx, url)
	if err != nil {
		return nil, err
	}
	defer func() { _ = body.Close() }()
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, &model.Error{
			Code: model.CodePlatform, Message: url + " is larger than " + strconv.FormatInt(limit, 10) + " bytes",
			Hint: "", Entries: nil, Err: nil,
		}
	}
	return data, nil
}
