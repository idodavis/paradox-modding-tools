package wiki

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"paradox-modding-tools/internal/engine/game"
	"paradox-modding-tools/internal/fetch"
	"paradox-modding-tools/services/app"
	"paradox-modding-tools/services/workspace"
)

var startApp = sync.OnceValue(func() *application.App {
	return application.New(application.Options{})
})

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}

func TestClient_ParseArticle(t *testing.T) {
	input := `<script>alert(1)</script><style>p{}</style><noscript>none</noscript><nav>menu</nav>` +
		`<div class="navbox"><p>navigation</p></div><div id="toc"><ul><li>contents</li></ul></div><!-- comment -->` +
		`<table class="infobox"><tr><td>box</td></tr></table><p>cited<sup id="cite_ref-1">[1]</sup><sup></sup></p>` +
		`<h1 id="one" class="x">One</h1>` +
		`<h2 id="two"><span class="mw-headline" id="Two">Two</span><span class="mw-editsection">[edit]</span></h2>` +
		`<h3 id="three">Three</h3><h4>Four</h4>` +
		`<div class="box" style="color:red"><p onclick="x()">Text <b>b</b> <i>i</i> <strong>s</strong> <em>e</em> ` +
		`<code>c</code><br>after</p></div>` +
		`<p><a href="/wiki/Foo" title="t">relative</a> <a href="#Two">inside</a> <a href="http://example.com/x">web</a> ` +
		`<a href="javascript:alert(2)">script</a> <a href="mailto:a@b.c">mail</a></p>` +
		`<ul><li>item</li></ul><ol><li>step</li></ol><img src="/images/a.png" alt="Alt" width="5"><hr>` +
		`<table><thead><tr><th>head</th></tr></thead><tbody><tr><td colspan="2" style="x">cell</td></tr></tbody></table>` +
		`<table><tr><td>1</td></tr><tr><td>2</td></tr><tr><td>3</td></tr></table>` +
		`<pre>code block</pre><section><span id="stray">wrapped</span></section>` +
		`<h2>References</h2><p>gone</p><h3>Under it</h3><p>gone too</p><h2>Last</h2><p>kept</p>`

	client := &Client{origin: &url.URL{Scheme: "http", Host: "wiki.test"}}
	article, err := client.parseArticle(input)
	if err != nil {
		t.Fatalf("parseArticle() error: %v", err)
	}

	want := `<p>cited</p><h1 id="one">One</h1><h2 id="two"><span id="Two"></span>Two</h2><h3 id="three">Three</h3>` +
		`<h4 id="section-4">Four</h4><p>Text <b>b</b> <i>i</i> <strong>s</strong> <em>e</em> <code>c</code><br/>after</p>` +
		`<p><a href="http://wiki.test/wiki/Foo" data-opens="page:Foo">relative</a> <a href="#Two">inside</a> ` +
		`<a href="http://example.com/x">web</a> script mail</p>` +
		`<ul><li>item</li></ul><ol><li>step</li></ol><hr/>` +
		`<table><thead><tr><th>head</th></tr></thead><tbody><tr><td colspan="2">cell</td></tr></tbody></table>` +
		`<details><summary>Table, 3 rows</summary><table><tbody><tr><td>1</td></tr><tr><td>2</td></tr>` +
		`<tr><td>3</td></tr></tbody></table></details><pre>code block</pre>wrapped<h2 id="section-5">Last</h2><p>kept</p>`
	if article.HTML != want {
		t.Errorf("parseArticle =\n%s\nwant\n%s", article.HTML, want)
	}
}

func TestService_FindPages(t *testing.T) {
	service, ws := openService(t)
	titles := []string{
		"Event modding",
		"Scripting",
		"Scripted effects",
		"GUI modding",
		"Script",
		"Advanced scripted effects tips",
		"Scripted effect",
		"GUI",
	}
	listing := PageList{Pages: titles, RefreshedAt: time.Now()}
	client := service.resolveClient(ws)
	if err := app.WriteJSON(client.resolveListingPath(), listing); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		filePath string
		want     []string
	}{
		{
			filePath: filepath.Join(resolveFixture(t, "ck3"), "game", "common", "scripted_effects", "v_effects.txt"),
			want:     []string{"Scripted effect", "Scripted effects", "Advanced scripted effects tips", "Script"},
		},
		{
			filePath: filepath.Join(resolveFixture(t, "ck3"), "game", "gui", "window.gui"),
			want:     []string{"GUI"},
		},
	}

	for _, test := range tests {
		got, err := service.FindPages(test.filePath)
		if err != nil || !slices.Equal(got, test.want) {
			t.Errorf("FindPages(%s) = %q, %v, want %q", filepath.Base(test.filePath), got, err, test.want)
		}
	}
}

func TestService_ListPatchNotes(t *testing.T) {
	service, ws := openService(t)
	client := service.resolveClient(ws)
	const minor = "1.30"
	listing := PageList{
		Versions:    []string{"1.9", minor, "1.30.X", "1.10"},
		RefreshedAt: time.Now(),
	}
	if err := app.WriteJSON(client.resolveListingPath(), listing); err != nil {
		t.Fatal(err)
	}

	keepPage(t, client, `<h2><span id="Modding">Modding</span></h2><p>text</p>`, "Patch 1.9")
	keepPage(t, client, `<h2>Balance</h2><p>some modding is mentioned in a <b>paragraph</b>, released on 2026-09-30</p>`,
		"Patch 1.30")
	keepPage(t, client, `<h3>Modding changes</h3>`, "Patch 1.30.X")

	notes, err := service.ListPatchNotes()
	want := []PatchNotes{
		{Version: minor, Released: "2026-09-30", Title: "Patch 1.30", HasModding: false},
		{Version: "1.30.X", Released: "", Title: "Patch 1.30.X", HasModding: true},
		{Version: "1.10", Released: "", Title: "Patch 1.10", HasModding: false},
		{Version: "1.9", Released: "", Title: "Patch 1.9", HasModding: true},
	}
	if err != nil || !slices.Equal(notes, want) {
		t.Errorf("ListPatchNotes() = %+v, %v, want %+v", notes, err, want)
	}
}

func TestService_ResolveClient(t *testing.T) {
	cacheFolder := t.TempDir()
	service := &Service{
		Workspace: &workspace.Service{
			Config: &app.ConfigFile{Folders: app.Folders{Cache: cacheFolder}},
		},
		Fetch: fetch.New(cacheFolder),
	}

	ck3 := &workspace.Workspace{Game: game.LookupGame("ck3")}
	first := service.resolveClient(ck3)
	if service.resolveClient(ck3) != first {
		t.Error("second resolveClient(ck3) created a different client")
	}

	vic3 := service.resolveClient(&workspace.Workspace{Game: game.LookupGame("vic3")})
	if vic3 == first || vic3.game.ID != "vic3" {
		t.Errorf("resolveClient(vic3) = %+v", vic3.game)
	}
}

func TestClient_Refresh(t *testing.T) {
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		query := request.URL.Query()
		var body string
		switch {
		case query.Get("action") == "parse" && query.Get("page") == "Missing":
			body = `{"error":{"code":"missingtitle","info":"no such page"}}`
		case query.Get("prop") == "info":
			var pages []string
			for _, title := range strings.Split(query.Get("titles"), "|") {
				pages = append(pages, fmt.Sprintf(`{"title":%q,"lastrevid":7}`, title))
			}

			body = fmt.Sprintf(`{"query":{"pages":[%s]}}`, strings.Join(pages, ","))
		case query.Get("action") == "parse":
			text := `<script>x</script><h2>Modding</h2><p>` + query.Get("page") + `</p><a href="/wiki/Foo">link</a>`
			body = fmt.Sprintf(`{"parse":{"title":%q,"text":%q,"revid":7}}`, query.Get("page"), text)
		case query.Get("cmtitle") == "Category:Modding" && query.Get("cmcontinue") == "":
			body = `{"continue":{"cmcontinue":"next","continue":"-||"},` +
				`"query":{"categorymembers":[{"title":"Traits"}]}}`
		case query.Get("cmtitle") == "Category:Modding":
			body = `{"query":{"categorymembers":[{"title":"Decisions"}]}}`
		default:
			body = `{"query":{"categorymembers":[{"title":"Patches"},{"title":"Patch 1.20"},` +
				`{"title":"Patch 1.1.X"},{"title":"Patch notes"}]}}`
		}

		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	})

	cacheFolder := t.TempDir()
	fetchClient := fetch.NewWithTransport(cacheFolder, transport)
	client := newClient(cacheFolder, game.LookupGame("ck3"), fetchClient)
	keepPage(t, client, "<p>kept</p>", "Traits")

	var lastDone, lastTotal int
	if err := client.Refresh(func(done, total int) { lastDone, lastTotal = done, total }); err != nil {
		t.Fatal(err)
	}

	if lastDone != 3 || lastTotal != 3 {
		t.Errorf("Refresh progress = %d of %d, want 3 of 3", lastDone, lastTotal)
	}

	listing, ok := client.LoadListing()
	if !ok || len(listing.Pages) != 2 || listing.Pages[1] != "Decisions" ||
		!slices.Equal(listing.Versions, []string{"1.20", "1.1.X"}) {
		t.Errorf("LoadListing() = %+v, %v", listing, ok)
	}

	if page, ok := client.LoadPage("Traits"); !ok || page.HTML != "<p>kept</p>" {
		t.Errorf("cached page Traits was overwritten: %+v, %v", page, ok)
	}

	want := `<h2 id="section-1">Modding</h2><p>Decisions</p>` +
		`<a href="https://ck3.paradoxwikis.com/wiki/Foo" data-opens="page:Foo">link</a>`
	if page, ok := client.LoadPage("Decisions"); !ok || page.HTML != want {
		t.Errorf("LoadPage(Decisions) = %q, %v, want %q", page.HTML, ok, want)
	}

	if _, err := client.FetchPage("Missing"); err == nil || !strings.Contains(err.Error(), "Missing") {
		t.Errorf("FetchPage(Missing) = %v, want error mentioning Missing", err)
	}
}

func TestService_RefreshWithoutWorkspace(t *testing.T) {
	startApp()
	sent := make(chan struct{}, 1)
	unhook := application.Get().Event.On(EventUpdated, func(*application.CustomEvent) {
		sent <- struct{}{}
	})
	defer unhook()

	service := &Service{Workspace: &workspace.Service{}}
	if err := service.Refresh(); err == nil {
		t.Error("Refresh() without workspace = nil error, want error")
	}

	select {
	case <-sent:
	case <-time.After(5 * time.Second):
		t.Error("Refresh() did not emit EventUpdated")
	}
}

func TestRefreshInstalls(t *testing.T) {
	for _, gameID := range []string{"ck3", "vic3", "eu5"} {
		t.Run(gameID, func(t *testing.T) {
			variable := "PMT_TEST_INSTALL_" + strings.ToUpper(gameID)
			if os.Getenv(variable) == "" {
				t.Skipf("%s is not set", variable)
			}

			cacheFolder := t.TempDir()
			client := newClient(cacheFolder, game.LookupGame(gameID), fetch.New(cacheFolder))
			pages := 0
			start := time.Now()
			if err := client.Refresh(func(done, _ int) { pages = done }); err != nil {
				t.Fatal(err)
			}

			listing, _ := client.LoadListing()
			t.Logf("%d pages read in %s: %d modding pages, %d patch versions",
				pages, time.Since(start).Round(time.Second), len(listing.Pages), len(listing.Versions))
		})
	}
}

func resolveFixture(t *testing.T, parts ...string) string {
	t.Helper()

	folder, err := filepath.Abs(filepath.Join(append([]string{"..", "..", "internal", "testdata"}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}

	return folder
}

func openService(t *testing.T) (*Service, *workspace.Workspace) {
	t.Helper()

	startApp()
	for _, variable := range []string{"APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(variable, t.TempDir())
	}

	config, err := app.OpenConfig()
	if err != nil {
		t.Fatal(err)
	}

	err = config.Update("", func(records *app.Config) error {
		records.Installs = []app.Install{{ID: "i1", Game: "ck3", Path: resolveFixture(t, "ck3")}}
		records.Workspaces = []app.Workspace{{
			ID:       "w1",
			Name:     "Test",
			Install:  "i1",
			Language: "english",
		}}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	wsp := &workspace.Service{Config: config, Jobs: &app.Jobs{}, Build: "1"}
	wsp.Open("w1")
	t.Cleanup(func() { _ = wsp.ServiceShutdown() })
	ws, err := wsp.OpenWorkspace()
	if err != nil {
		t.Fatal(err)
	}

	return &Service{
		Workspace: wsp,
		Fetch:     fetch.New(config.Folders.Cache),
	}, ws
}

func keepPage(t *testing.T, client *Client, rawHTML, title string) {
	t.Helper()

	article, err := client.parseArticle(rawHTML)
	if err != nil {
		t.Fatal(err)
	}

	page := Page{
		Title:      title,
		HTML:       article.HTML,
		Headings:   article.Headings,
		FetchedAt:  time.Now(),
		Revision:   7,
		HasModding: hasModdingHeading(article.Headings),
		Released:   resolveReleased(article.Text),
	}
	if err := app.WriteJSON(client.resolvePath(title), page); err != nil {
		t.Fatal(err)
	}
}
