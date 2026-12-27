package notify

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestRequestErrorsDoNotExposeTokens(t *testing.T) {
	const marker = "sensitive-placeholder"
	for _, test := range []string{"eof", "transport", "response"} {
		t.Run(test, func(t *testing.T) {
			tg := NewTelegram(marker, nil, 0, "", "")
			tg.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if !strings.Contains(r.URL.Path, marker) {
					t.Fatal("missing test marker")
				}
				switch test {
				case "eof":
					return nil, io.EOF
				case "transport":
					return nil, errors.New("connection failed: " + marker)
				default:
					return &http.Response{StatusCode: 400, Status: marker, Body: io.NopCloser(strings.NewReader(marker))}, nil
				}
			})
			ctx := context.Background()
			_, pollErr := tg.GetUpdates(ctx, 1, 1)
			for _, err := range []error{pollErr, tg.AnswerCallback(ctx, "id", "text"), tg.send(ctx, "42", 0, "text", nil)} {
				if err == nil || strings.Contains(err.Error(), marker) || strings.Contains(err.Error(), "https://") {
					t.Fatal("unsafe or missing error")
				}
				if test == "eof" && !errors.Is(err, io.EOF) {
					t.Fatal("lost known error")
				}
				if test == "response" && !strings.Contains(err.Error(), "400") {
					t.Fatal("lost HTTP status")
				}
			}
		})
	}
}
