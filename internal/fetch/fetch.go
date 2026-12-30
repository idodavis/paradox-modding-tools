// Package fetch is PMT's one way to the network: it asks the servers PMT takes something from, and
// keeps what they answered. It asks no other server, asks none faster than it takes, and asks none
// that has said it takes no more until the time it gave.
//
// Every error names its server in words a user can read. One that a caller may tell apart is a
// LimitError, ErrWebPage, or the error of a ctx that is done.
package fetch

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"paradox-modding-tools/internal/files"
)

// A server is one that PMT asks.
type server struct {
	// Name is what an error calls it.
	Name string

	// Hosts are its hosts. Each host below one, as eu5.paradoxwikis.com, is the server's too.
	Hosts []string

	// Delay is how long PMT waits after one question before it asks the same host the next.
	Delay time.Duration

	// HasWebPages is whether a web page is an answer PMT asks it for.
	HasWebPages bool
}

// servers are the servers PMT asks, and no other.
var servers = []server{
	{Name: "the game's wiki", Hosts: []string{"paradoxwikis.com"}, Delay: 500 * time.Millisecond},
	// The second holds a release's files, which GitHub sends an asker on to.
	{Name: "GitHub", Hosts: []string{"github.com", "githubusercontent.com"}},
	{Name: "the registry of agents", Hosts: []string{"agentclientprotocol.com"}},
	{Name: "npm", Hosts: []string{"registry.npmjs.org"}},
	{Name: "nodejs.org", Hosts: []string{"nodejs.org"}},
	{Name: "Google", Hosts: []string{"storage.googleapis.com"}},
	{
		// The last two hold the pictures of Workshop items, the older items' in the last.
		Name:        "Steam",
		Hosts:       []string{"steamcommunity.com", "steamusercontent.com", "steamuserimages-a.akamaihd.net"},
		HasWebPages: true,
	},
}

// lookupServer returns the server an address is of, and an error where PMT asks no such server.
func lookupServer(address *url.URL) (server, error) {
	isOfAddress := func(host string) bool {
		return address.Hostname() == host || strings.HasSuffix(address.Hostname(), "."+host)
	}

	for _, known := range servers {
		if address.Scheme == "https" && slices.ContainsFunc(known.Hosts, isOfAddress) {
			return known, nil
		}
	}

	return server{}, fmt.Errorf("PMT takes nothing from %s", address.Redacted())
}

// ErrWebPage is the error of a server that answers with a web page where it was asked for something
// else, as a wiki that wants to see a browser first. Asking on does not help.
var ErrWebPage = errors.New("it answered with a web page for a browser")

// A LimitError is the error of a server that takes no more questions for now.
type LimitError struct {
	Server string
	Until  time.Time // when PMT asks it again
}

func (e *LimitError) Error() string {
	return fmt.Sprintf("%s takes no more questions until %s", e.Server, e.Until.Local().Format("15:04"))
}

// A ServerAnswer is what a server answered, as PMT keeps it.
type ServerAnswer struct {
	Content []byte

	// FetchedAt is when the server last said that this is its answer.
	FetchedAt time.Time

	// Revision is the revision it was asked for as, and "" where the caller named none.
	Revision string

	// ETag is the server's own mark for the answer, by which it can say that nothing has changed.
	ETag string
}

// A Client asks servers and keeps their answers. Several goroutines may use it at once.
type Client struct {
	http   http.Client
	folder string

	mu sync.Mutex

	// nextAt is when each host may be asked again by its server's Delay, and limits are the hosts
	// that take no more questions. mu guards both.
	nextAt map[string]time.Time
	limits map[string]*LimitError
}

// New returns a Client that keeps answers in a folder, which need not exist yet.
func New(folder string) *Client {
	return NewWithTransport(folder, nil)
}

// NewWithTransport returns a Client using transport (or http.DefaultTransport when nil).
func NewWithTransport(folder string, transport http.RoundTripper) *Client {
	verifyRedirect := func(request *http.Request, _ []*http.Request) error {
		_, err := lookupServer(request.URL)

		return err
	}

	return &Client{
		http:   http.Client{Transport: transport, CheckRedirect: verifyRedirect},
		folder: folder,
		nextAt: map[string]time.Time{},
		limits: map[string]*LimitError{},
	}
}

// Fetch returns what a server answers at an address, and keeps nothing. It tells report how much of
// the answer has come, in percent, where that is not nil and the server says how much there is.
func (c *Client) Fetch(ctx context.Context, address string, report func(percent int)) ([]byte, error) {
	answer, err := c.ask(ctx, address, "", report)

	return answer.Content, err
}

// FetchVerified is Fetch for a file whose SHA-256 its maker gives, in hexadecimal. A file with
// another one is an error, and is not returned.
func (c *Client) FetchVerified(
	ctx context.Context, address, wantSum string, report func(percent int),
) ([]byte, error) {
	content, err := c.Fetch(ctx, address, report)
	if err != nil {
		return nil, err
	}

	sum := sha256.Sum256(content)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), wantSum) {
		return nil, fmt.Errorf("%s is not the file its maker says it is", address)
	}

	return content, nil
}

// FetchKept returns the answer PMT keeps for an address while it is younger than maxAge, and else
// asks the server and keeps what it answers. Where asking fails, it returns the error with the
// answer it kept, which has no FetchedAt where it kept none.
func (c *Client) FetchKept(ctx context.Context, address string, maxAge time.Duration) (ServerAnswer, error) {
	kept, isKept := c.ReadKept(address)
	if isKept && time.Since(kept.FetchedAt) < maxAge {
		return kept, nil
	}

	return c.refresh(ctx, address, kept, "")
}

// FetchRevision is FetchKept for an answer whose newest revision the caller knows from elsewhere,
// as that of a wiki's page: the answer PMT keeps holds for as long as it is of that revision.
func (c *Client) FetchRevision(ctx context.Context, address, revision string) (ServerAnswer, error) {
	kept, isKept := c.ReadKept(address)
	if isKept && kept.Revision == revision {
		return kept, nil
	}

	return c.refresh(ctx, address, kept, revision)
}

// ReadKept returns the answer PMT keeps for an address, however old, and whether it keeps one. It
// asks no server.
func (c *Client) ReadKept(address string) (ServerAnswer, bool) {
	return files.ReadGob[ServerAnswer](c.resolvePath(address))
}

// refresh asks for the answer at an address again, and keeps it. Where that fails it returns the
// one that was kept.
func (c *Client) refresh(ctx context.Context, address string, kept ServerAnswer, revision string) (ServerAnswer, error) {
	answer, err := c.ask(ctx, address, kept.ETag, nil)
	if err != nil {
		return kept, err
	}

	if answer.Content == nil {
		answer.Content, answer.ETag = kept.Content, kept.ETag
	}
	answer.Revision = revision

	// One that cannot be kept is as good, and is asked for again the next time.
	_ = files.WriteGob(c.resolvePath(address), answer)

	return answer, nil
}

func (c *Client) resolvePath(address string) string {
	sum := sha256.Sum256([]byte(address))

	return filepath.Join(c.folder, hex.EncodeToString(sum[:])+".gob")
}

// silentTime is how long a server may send nothing. A large answer takes as long as it needs while
// some of it comes.
const silentTime = 30 * time.Second

// ask returns what a server answers at an address. The answer's Content is nil where the server
// says that the one with the given ETag still holds.
func (c *Client) ask(
	ctx context.Context, address, etag string, report func(percent int),
) (ServerAnswer, error) {
	const userAgent = "paradox-modding-tools (+https://github.com/idodavis/paradox-modding-tools)"

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return ServerAnswer{}, err
	}

	asked, err := lookupServer(request.URL)
	if err != nil {
		return ServerAnswer{}, err
	}
	if err := c.waitForTurn(ctx, request.URL.Host, asked); err != nil {
		return ServerAnswer{}, err
	}

	// Some wikis answer a request that does not say what it accepts with a page for a browser.
	request.Header.Set("Accept", "*/*")
	request.Header.Set("User-Agent", userAgent)
	if etag != "" {
		request.Header.Set("If-None-Match", etag)
	}

	silence := time.AfterFunc(silentTime, func() { cancel(fmt.Errorf("it sent nothing for %s", silentTime)) })
	defer silence.Stop()

	answer, err := c.receive(request, asked, silence, report)
	if err != nil {
		return ServerAnswer{}, describeError(asked, cmp.Or(context.Cause(ctx), err))
	}

	return answer, nil
}

// waitForTurn waits until a host may be asked its next question. A host that takes no more
// questions is an error.
func (c *Client) waitForTurn(ctx context.Context, host string, asked server) error {
	c.mu.Lock()
	turn := time.Now()
	if next := c.nextAt[host]; next.After(turn) {
		turn = next
	}
	c.nextAt[host] = turn.Add(asked.Delay)
	c.mu.Unlock()

	select {
	case <-time.After(time.Until(turn)):
	case <-ctx.Done():
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	// The question before this one may have met the limit.
	if limit := c.limits[host]; limit != nil && time.Now().Before(limit.Until) {
		return limit
	}

	return nil
}

// receive sends a request and returns the answer. It puts silence off at each part that comes.
func (c *Client) receive(
	request *http.Request, asked server, silence *time.Timer, report func(percent int),
) (ServerAnswer, error) {
	response, err := c.http.Do(request)
	if err != nil {
		return ServerAnswer{}, err
	}

	defer func() { _ = response.Body.Close() }()

	answer := ServerAnswer{FetchedAt: time.Now(), ETag: response.Header.Get("ETag")}
	if limit := findLimit(asked, response); limit != nil {
		c.mu.Lock()
		c.limits[request.URL.Host] = limit
		c.mu.Unlock()

		return ServerAnswer{}, limit
	}
	if response.StatusCode == http.StatusNotModified {
		return answer, nil
	}

	isWebPage := strings.HasPrefix(response.Header.Get("Content-Type"), "text/html")
	if isWebPage && !asked.HasWebPages {
		return ServerAnswer{}, ErrWebPage
	}
	if response.StatusCode != http.StatusOK {
		return ServerAnswer{}, fmt.Errorf("it answered %s", response.Status)
	}

	answer.Content, err = io.ReadAll(&answerReader{
		body: response.Body, silence: silence, report: report, length: response.ContentLength,
	})

	return answer, err
}

// findLimit returns the limit an answer says the server has met, and nil for any other answer. The
// time is the one the server names, and a minute from now where it names none.
func findLimit(asked server, response *http.Response) *LimitError {
	hasNoneLeft := response.StatusCode == http.StatusForbidden && response.Header.Get("X-RateLimit-Remaining") == "0"
	if response.StatusCode != http.StatusTooManyRequests && !hasNoneLeft {
		return nil
	}

	limit := &LimitError{Server: asked.Name, Until: time.Now().Add(time.Minute)}
	retryAfter := response.Header.Get("Retry-After")
	if seconds, err := strconv.Atoi(retryAfter); err == nil {
		limit.Until = time.Now().Add(time.Duration(seconds) * time.Second)
	} else if date, err := http.ParseTime(retryAfter); err == nil {
		limit.Until = date
	} else if reset, err := strconv.ParseInt(response.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
		limit.Until = time.Unix(reset, 0)
	}

	return limit
}

// describeError returns the error of a question with the server's name before it. A LimitError
// names it already, and one that was canceled is nobody's fault.
func describeError(asked server, err error) error {
	if _, ok := errors.AsType[*LimitError](err); ok || errors.Is(err, context.Canceled) {
		return err
	}

	// Go's error says the whole address again, and a user knows it as the server.
	if requestErr, ok := errors.AsType[*url.Error](err); ok {
		err = requestErr.Err
	}

	return fmt.Errorf("%s cannot be read: %w", asked.Name, err)
}

// An answerReader reads the body of an answer.
type answerReader struct {
	body    io.Reader
	silence *time.Timer

	// report is told each new percent of length that has come. It may be nil, and length is -1
	// where the server does not say it.
	report  func(percent int)
	length  int64
	count   int64
	percent int
}

func (r *answerReader) Read(content []byte) (int, error) {
	count, err := r.body.Read(content)
	r.silence.Reset(silentTime)

	r.count += int64(count)
	if r.report == nil || r.length <= 0 {
		return count, err
	}
	if percent := int(r.count * 100 / r.length); percent != r.percent {
		r.percent = percent
		r.report(percent)
	}

	return count, err
}
