package fetch

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const (
	wikiAddress   = "https://eu5.paradoxwikis.com/api.php?action=query"
	gitHubAddress = "https://api.github.com/repos/owner/name/commits/HEAD"
)

func TestClient_Fetch(t *testing.T) {
	client := newTestClient(t, func(request *http.Request) *http.Response {
		if request.Header.Get("User-Agent") == "" || request.Header.Get("Accept") == "" {
			return makeResponse(http.StatusBadRequest, "no headers")
		}

		return makeResponse(http.StatusOK, strings.Repeat("a", 2000))
	})

	var percents []int
	content, err := client.Fetch(t.Context(), gitHubAddress, func(percent int) { percents = append(percents, percent) })
	if err != nil {
		t.Fatalf("Fetch(%q) returned an error: %v", gitHubAddress, err)
	}
	if got, want := len(content), 2000; got != want {
		t.Errorf("Fetch(%q) returned %d bytes, want %d", gitHubAddress, got, want)
	}
	if !slices.IsSorted(percents) || !slices.Contains(percents, 100) {
		t.Errorf("Fetch(%q) reported %v, want it to rise to 100", gitHubAddress, percents)
	}
}

func TestClient_FetchErrors(t *testing.T) {
	webPage := func(*http.Request) *http.Response {
		response := makeResponse(http.StatusOK, "<html>Client Challenge</html>")
		response.Header.Set("Content-Type", "text/html; charset=utf-8")

		return response
	}

	tests := []struct {
		name    string
		address string
		answer  func(*http.Request) *http.Response
		want    string
		wantErr bool
	}{
		{name: "other_server", address: "https://example.com/", answer: webPage, wantErr: true},
		{name: "server_by_ending", address: "https://notgithub.com/", answer: webPage, wantErr: true},
		{name: "no_encryption", address: "http://github.com/", answer: webPage, wantErr: true},
		{name: "page_for_a_browser", address: wikiAddress, answer: webPage, wantErr: true},
		{
			name: "page_asked_for", address: "https://steamcommunity.com/workshop/", answer: webPage,
			want: "<html>Client Challenge</html>",
		},
		{
			name: "missing", address: gitHubAddress, wantErr: true,
			answer: func(*http.Request) *http.Response { return makeResponse(http.StatusNotFound, "{}") },
		},
		{
			name: "redirect_to_other_server", address: gitHubAddress, wantErr: true,
			answer: func(*http.Request) *http.Response {
				response := makeResponse(http.StatusFound, "")
				response.Header.Set("Location", "https://example.com/")

				return response
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			content, err := newTestClient(t, test.answer).Fetch(t.Context(), test.address, nil)
			if (err != nil) != test.wantErr {
				t.Errorf("Fetch(%q) returned the error %v, want an error: %t", test.address, err, test.wantErr)
			}
			if got := string(content); got != test.want {
				t.Errorf("Fetch(%q) = %q, want %q", test.address, got, test.want)
			}
		})
	}
}

func TestClient_FetchVerified(t *testing.T) {
	const address = "https://nodejs.org/dist/v24.1.0/node.zip"
	client := newTestClient(t, func(*http.Request) *http.Response { return makeResponse(http.StatusOK, "abc") })

	tests := []struct {
		wantSum string
		want    string
		wantErr bool
	}{
		{wantSum: "BA7816BF8F01CFEA414140DE5DAE2223B00361A396177A9CB410FF61F20015AD", want: "abc"},
		{wantSum: "ca978112ca1bbdcafac231b39a23dc4da786eff8147c4e72b9807785afee48bb", wantErr: true},
		{wantSum: "", wantErr: true},
	}

	for _, test := range tests {
		got, err := client.FetchVerified(t.Context(), address, test.wantSum, nil)
		if gotErr := err != nil; gotErr != test.wantErr || string(got) != test.want {
			t.Errorf("FetchVerified(%q) of \"abc\" = %q, %v, want %q and an error: %t",
				test.wantSum, got, err, test.want, test.wantErr)
		}
	}
}

func TestClient_FetchDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := newTestClient(t, func(*http.Request) *http.Response { return makeResponse(http.StatusOK, "{}") })

		began := time.Now()
		for range 3 {
			if _, err := client.Fetch(t.Context(), wikiAddress, nil); err != nil {
				t.Fatalf("Fetch(%q) returned an error: %v", wikiAddress, err)
			}
		}
		if got, want := time.Since(began), time.Second; got != want {
			t.Errorf("three questions to a wiki took %s, want %s", got, want)
		}
	})
}

func TestClient_FetchLimit(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		headers map[string]string
		want    time.Duration
	}{
		{name: "seconds", status: http.StatusTooManyRequests, headers: map[string]string{"Retry-After": "90"}, want: 90 * time.Second},
		{
			// The fake clock begins at this day's midnight.
			name: "date", status: http.StatusTooManyRequests,
			headers: map[string]string{"Retry-After": "Sat, 01 Jan 2000 02:00:00 GMT"}, want: 2 * time.Hour,
		},
		{
			name: "none_left", status: http.StatusForbidden,
			headers: map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Reset": "946688400"}, want: time.Hour,
		},
		{name: "no_time", status: http.StatusTooManyRequests, want: time.Minute},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				count := 0
				client := newTestClient(t, func(*http.Request) *http.Response {
					count++
					if count > 1 {
						return makeResponse(http.StatusOK, "{}")
					}

					response := makeResponse(test.status, "")
					for name, value := range test.headers {
						response.Header.Set(name, value)
					}

					return response
				})

				for range 2 {
					_, err := client.Fetch(t.Context(), gitHubAddress, nil)
					limit, ok := errors.AsType[*LimitError](err)
					if !ok {
						t.Fatalf("Fetch(%q) returned the error %v, want a LimitError", gitHubAddress, err)
					}
					if got := time.Until(limit.Until); got != test.want {
						t.Errorf("Fetch(%q) may ask again in %s, want %s", gitHubAddress, got, test.want)
					}
				}
				if count != 1 {
					t.Errorf("the server was asked %d times before its limit ended, want 1", count)
				}

				time.Sleep(test.want)
				if _, err := client.Fetch(t.Context(), gitHubAddress, nil); err != nil {
					t.Errorf("Fetch(%q) after the limit returned an error: %v", gitHubAddress, err)
				}
			})
		})
	}
}

func TestClient_FetchSilence(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		client := New(t.TempDir())
		client.http.Transport = roundTripper(func(request *http.Request) (*http.Response, error) {
			<-request.Context().Done()

			return nil, request.Context().Err()
		})

		began := time.Now()
		if _, err := client.Fetch(t.Context(), gitHubAddress, nil); err == nil || errors.Is(err, context.Canceled) {
			t.Errorf("Fetch from a silent server returned the error %v, want one that says so", err)
		}
		if got := time.Since(began); got != silentTime {
			t.Errorf("Fetch waited %s for a silent server, want %s", got, silentTime)
		}
	})
}

func TestClient_FetchStopped(t *testing.T) {
	client := newTestClient(t, func(*http.Request) *http.Response { return makeResponse(http.StatusOK, "{}") })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := client.Fetch(ctx, gitHubAddress, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("Fetch with a ctx that is done returned the error %v, want context.Canceled", err)
	}
}

func TestClient_FetchKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const etag = `"one"`

		var asked []string // the ETag of each question
		client := newTestClient(t, func(request *http.Request) *http.Response {
			asked = append(asked, request.Header.Get("If-None-Match"))
			if len(asked) == 3 {
				return makeResponse(http.StatusInternalServerError, "")
			}
			if request.Header.Get("If-None-Match") == etag {
				return makeResponse(http.StatusNotModified, "")
			}

			response := makeResponse(http.StatusOK, "first")
			response.Header.Set("ETag", etag)

			return response
		})

		if kept, ok := client.ReadKept(gitHubAddress); ok {
			t.Errorf("ReadKept(%q) = %+v before anything was fetched, want none", gitHubAddress, kept)
		}

		// Each is asked a day after the one before: it is new, then the same, then not answered.
		for _, wantErr := range []bool{false, false, true} {
			for range 2 {
				answer, err := client.FetchKept(t.Context(), gitHubAddress, time.Hour)
				if (err != nil) != wantErr {
					t.Errorf("FetchKept(%q) returned the error %v, want an error: %t", gitHubAddress, err, wantErr)
				}
				if got, want := string(answer.Content), "first"; got != want {
					t.Errorf("FetchKept(%q) = %q, want %q", gitHubAddress, got, want)
				}
				if wantErr {
					break
				}
			}

			time.Sleep(24 * time.Hour)
		}

		if want := []string{"", etag, etag}; !slices.Equal(asked, want) {
			t.Errorf("the server was asked with the ETags %q, want %q", asked, want)
		}
	})
}

func TestClient_FetchRevision(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		count := 0
		client := newTestClient(t, func(*http.Request) *http.Response {
			count++

			return makeResponse(http.StatusOK, "{}")
		})

		for _, revision := range []string{"100", "100", "101"} {
			answer, err := client.FetchRevision(t.Context(), wikiAddress, revision)
			if err != nil {
				t.Fatalf("FetchRevision(%q) returned an error: %v", revision, err)
			}
			if answer.Revision != revision {
				t.Errorf("FetchRevision(%q) returned revision %q", revision, answer.Revision)
			}

			time.Sleep(30 * 24 * time.Hour)
		}
		if want := 2; count != want {
			t.Errorf("the server was asked %d times for two revisions, want %d", count, want)
		}
	})
}

// A roundTripper answers requests in place of the network.
type roundTripper func(request *http.Request) (*http.Response, error)

func (r roundTripper) RoundTrip(request *http.Request) (*http.Response, error) { return r(request) }

func newTestClient(t *testing.T, answer func(*http.Request) *http.Response) *Client {
	t.Helper()

	client := New(t.TempDir())
	client.http.Transport = roundTripper(func(request *http.Request) (*http.Response, error) {
		response := answer(request)
		response.Request = request

		return response, nil
	})

	return client
}

func makeResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status, Status: http.StatusText(status), Header: http.Header{},
		Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)),
	}
}
