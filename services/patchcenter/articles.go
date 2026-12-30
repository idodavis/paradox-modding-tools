package patchcenter

import (
	"errors"
	"html"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/lang"
	"paradox-modding-tools/internal/markup"
	"paradox-modding-tools/internal/patch"
	"paradox-modding-tools/services/editor"
)

type articleFile struct {
	File     string
	Breaking bool
	New      bool
}

type markdownSection struct {
	title    string
	markdown string
	prose    []string
}

const (
	discordFile = "discord.md"
	renamedLine = "**Renamed**"
)

var (
	articleFiles = []articleFile{
		{File: "breaking_changes.md", Breaking: true},
		{File: "changes_breaking.md", Breaking: true},
		{File: "features.md", New: true},
		{File: "major_features.md", New: true},
		{File: "changes_features.md", New: true},
		{File: discordFile},
	}

	generatedTabs = map[string]string{
		"changes_script_docs.md": "script",
		"changes_data_types.md":  "data",
		"changes_files.md":       "files",
	}

	linkLine      = regexp.MustCompile(`^(?:[*-] )?\[[^\]]*\]\((?:\./)?[^):]+\)$|^\*\*Link:\*\*`)
	typeLine      = regexp.MustCompile(`^[*-] \[([^\]]+)\]\((?:\./)?types/([^)#/]+)\.md\)`)
	typeLink      = regexp.MustCompile(`\]\((?:\./)?types/([^)#/]+)\.md`)
	backtickKey   = regexp.MustCompile("`([A-Za-z_][A-Za-z0-9_.:]*)`")
	breakingTitle = regexp.MustCompile(`(?i)^breaking changes?$`)
	renameLine    = regexp.MustCompile("^[-*] `([^`]+)` -> `([^`]+)`$")
)

func readArticles(
	source archive, digests, folder string, schema *lang.Schema,
) ([]patch.Article, []patch.KeyRename, error) {
	var skipped error
	listedFiles := listArticleFiles(source.listFolder(folder))
	texts := make(map[string]string, len(listedFiles))
	for _, spec := range listedFiles {
		content, err := source.read(folder + "/" + spec.File)
		skipped = errors.Join(skipped, err)
		texts[spec.File] = files.DecodeText(content).Text
	}

	typeFolders := make(map[string]string)
	for line := range strings.Lines(texts[discordFile]) {
		if match := typeLine.FindStringSubmatch(strings.TrimSpace(line)); match != nil {
			typeFolders[match[2]] = match[1]
		}
	}

	baseAddress := "https://github.com/" + digests + "/blob/HEAD/" + strings.Trim(folder, "/") + "/"
	opensRule := makeOpensRule(baseAddress)

	var articles []patch.Article
	var renames []patch.KeyRename
	for _, spec := range listedFiles {
		for _, section := range splitSections(texts[spec.File]) {
			if isContents(section.prose) {
				continue
			}

			prose := strings.Join(section.prose, "\n")
			id := "article-" + strconv.Itoa(len(articles))
			heading := `<h2 id="` + id + `">` + html.EscapeString(section.title) + "</h2>"
			rendered, _ := markup.ParseMarkdown(section.markdown, markup.ArticleOptions{
				Address:         baseAddress,
				Opens:           opensRule,
				TopHeadingLevel: 3,
				IDPrefix:        id + "-",
			})
			articles = append(articles, patch.Article{
				ID:       id,
				Title:    section.title,
				New:      spec.New,
				Breaking: spec.Breaking || breakingTitle.MatchString(section.title),
				HTML:     heading + rendered.HTML,
				Folders:  listFolders(prose, typeFolders, schema),
				Keys:     listMatches(backtickKey, prose),
			})

			for _, rename := range listRenames(section.prose) {
				if !slices.Contains(renames, rename) {
					renames = append(renames, rename)
				}
			}
		}
	}

	return articles, renames, skipped
}

func listArticleFiles(listing []string) []articleFile {
	var filesList []articleFile
	for _, spec := range articleFiles {
		if slices.Contains(listing, spec.File) {
			filesList = append(filesList, spec)
		}
	}

	for _, name := range listing {
		isKnown := slices.ContainsFunc(articleFiles, func(spec articleFile) bool {
			return spec.File == name
		})
		if strings.HasSuffix(name, ".md") && !strings.HasPrefix(name, "changes_") && !isKnown {
			filesList = append(filesList, articleFile{File: name})
		}
	}

	return filesList
}

func makeOpensRule(baseAddress string) func(address *url.URL) string {
	return func(address *url.URL) string {
		clean := *address
		clean.Fragment = ""
		if strings.HasPrefix(clean.String(), baseAddress) {
			if tab := generatedTabs[path.Base(clean.Path)]; tab != "" {
				return "tab:" + tab
			}
		}

		return ""
	}
}

func splitSections(markdownText string) []markdownSection {
	var sections []markdownSection
	isCode := false
	for line := range strings.Lines(markdownText) {
		line = strings.TrimRight(line, "\r\n")
		isFence := strings.HasPrefix(strings.TrimSpace(line), "```")
		if isFence {
			isCode = !isCode
		}

		title, isHeading := strings.CutPrefix(line, "## ")
		switch {
		case isHeading && !isCode && !isFence:
			sections = append(sections, markdownSection{title: strings.TrimSpace(title)})

		case len(sections) > 0:
			last := &sections[len(sections)-1]
			last.markdown += line + "\n"
			if !isCode && !isFence {
				last.prose = append(last.prose, line)
			}
		}
	}

	return sections
}

func isContents(prose []string) bool {
	hasLink, hasText := false, false
	for _, line := range prose {
		line = strings.TrimSpace(line)
		isItem := strings.HasPrefix(line, "* ") || strings.HasPrefix(line, "- ")
		switch {
		case linkLine.MatchString(line):
			hasLink = true

		case isItem:
			return false
		}

		hasText = hasText || line != ""
	}

	return hasLink || !hasText
}

func listMatches(regexpRule *regexp.Regexp, text string) []string {
	var matches []string
	for _, match := range regexpRule.FindAllStringSubmatch(text, -1) {
		matches = append(matches, match[1])
	}

	slices.Sort(matches)

	return slices.Compact(matches)
}

func listFolders(
	prose string, typeFolders map[string]string, schema *lang.Schema,
) []string {
	var folders []string
	for _, docName := range listMatches(typeLink, prose) {
		folder := typeFolders[docName]
		if folder == "" {
			folder = findDatabaseFolder(docName, schema)
		}

		if folder != "" && !slices.Contains(folders, folder) {
			folders = append(folders, folder)
		}
	}

	slices.Sort(folders)

	return folders
}

func findDatabaseFolder(docName string, schema *lang.Schema) string {
	if schema == nil {
		return ""
	}

	var folders []string
	for _, database := range schema.Databases {
		folder := editor.DatabaseFolder(database)
		if (folder == docName || strings.HasSuffix(folder, "/"+docName)) &&
			!slices.Contains(folders, folder) {
			folders = append(folders, folder)
		}
	}

	if len(folders) != 1 {
		return ""
	}

	return folders[0]
}

func listRenames(prose []string) []patch.KeyRename {
	var renames []patch.KeyRename
	isListed := false
	for _, line := range prose {
		text := strings.TrimSpace(line)
		match := renameLine.FindStringSubmatch(text)
		switch {
		case text == "":

		case text == renamedLine:
			isListed = true

		case match != nil && isListed:
			renames = append(renames, patch.KeyRename{Key: match[1], Replacement: match[2]})

		default:
			isListed = false
		}
	}

	return renames
}
