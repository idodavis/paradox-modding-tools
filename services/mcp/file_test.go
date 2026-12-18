package mcp

import (
	"bytes"
	"image"
	"image/png"
	"path/filepath"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/jomini"
	"paradox-modding-tools/services/workspace"
)

func TestService_fileTools(t *testing.T) {
	service, home := makeService(t, map[string]string{
		traitsPath:                "brave = { opposites = { gone } }\r\n",
		"common/traits/typed.txt": "a = { }\n",
		"gfx/interface/icon.dds":  "",
		textsPath: "\xef\xbb\xbfl_english:\n trait_brave: \"Brave\"\n trait_brave_desc: \"Fears nothing.\"\n" +
			" trait_kind: \"Kind\"\n trait_kind_desc: \"Gives.\"\n",
	})
	writeFile(t, home, "agents/plan.md", "First.")
	writeFile(t, home, "secret.txt", "")

	typedPath := filepath.Join(home, modID, "common", "traits", "typed.txt")
	opened, err := service.workspace.OpenText(typedPath)
	if err != nil {
		t.Fatalf("OpenText() returned an error: %v", err)
	}
	typed := []workspace.TextEdit{{Range: jomini.Range{StartLine: 1, StartColumn: 1, EndLine: 1, EndColumn: 2}, Text: "b"}}
	if _, err := service.workspace.EditText(typedPath, opened.Version, typed); err != nil {
		t.Fatalf("EditText() returned an error: %v", err)
	}

	client := connect(t, service)
	tests := []struct {
		name      string
		tool      string
		arguments map[string]any
		want      string
		wantErr   bool
	}{
		{
			name:      "read_file_of_the_game_that_a_mod_hides",
			tool:      "read_file",
			arguments: map[string]any{"path": "~/ck3/game/common/traits/00_traits.txt", "line": 2, "limit": 1},
			want: "~/ck3/game/common/traits/00_traits.txt is in the game. It is read only: the game's own files are not " +
				"changed. The game does not read it: Feasts has a file at the same path later in the load order, and the game " +
				"reads that one. These are lines 2 to 2 of 3.\n\ncalm = { opposites = { lustful } }",
		},
		{
			name:      "read_file_with_unsaved_text",
			tool:      "read_file",
			arguments: map[string]any{"path": "~/feasts/common/traits/typed.txt"},
			want: "~/feasts/common/traits/typed.txt is in Feasts. The user has changes in it that are not saved, and this " +
				"text has them.\n\nb = { }\n",
		},
		{
			name:      "read_file_of_the_agent_folder",
			tool:      "read_file",
			arguments: map[string]any{"path": "~/agents/plan.md"},
			want:      "~/agents/plan.md is in the agent folder.\n\nFirst.",
		},
		{
			name:      "read_file_outside_the_workspace",
			tool:      "read_file",
			arguments: map[string]any{"path": "~/feasts/../secret.txt"},
			want: "~/feasts/../secret.txt is in none of the mods, the game and the agent folder; read_guide with the topic " +
				"workspace lists their folders",
			wantErr: true,
		},
		{
			name:      "read_file_that_is_gone",
			tool:      "read_file",
			arguments: map[string]any{"path": "~/feasts/gone.txt"},
			want:      "there is no file ~/feasts/gone.txt; find_files finds files by name",
			wantErr:   true,
		},
		{
			name:      "read_file_of_an_image",
			tool:      "read_file",
			arguments: map[string]any{"path": "~/feasts/gfx/interface/icon.dds"},
			want:      "~/feasts/gfx/interface/icon.dds is not a text; view_image shows an image",
			wantErr:   true,
		},
		{
			name:      "judge_file",
			tool:      "judge_file",
			arguments: map[string]any{"path": "~/feasts/common/traits/00_traits.txt"},
			want:      "error, line 1 (unresolved-reference): Nothing in traits is named gone.",
		},
		{
			name:      "judge_file_with_a_text_to_write",
			tool:      "judge_file",
			arguments: map[string]any{"path": "~/feasts/common/traits/new.txt", "text": "\xef\xbb\xbfkind = { opposites = { brave } }\n"},
			want:      "PMT's checks find nothing wrong in ~/feasts/common/traits/new.txt.",
		},
		{
			name:      "judge_file_of_the_game",
			tool:      "judge_file",
			arguments: map[string]any{"path": "~/ck3/game/common/traits/00_traits.txt"},
			want:      "PMT judges the files of mods, and ~/ck3/game/common/traits/00_traits.txt is in the game",
			wantErr:   true,
		},
		{
			name:      "list_folder",
			tool:      "list_folder",
			arguments: map[string]any{"path": "~/feasts"},
			want:      "common/\ngfx/\nlocalization/\ndescriptor.mod",
		},
		{
			name:      "find_files",
			tool:      "find_files",
			arguments: map[string]any{"query": "01_tra"},
			want:      "~/other/common/traits/01_traits.txt",
		},
		{
			name:      "find_files_with_none",
			tool:      "find_files",
			arguments: map[string]any{"query": "zzz"},
			want:      `no file of the mods or the game fits "zzz"; list_folder lists a folder`,
			wantErr:   true,
		},
		{
			name:      "list_copies",
			tool:      "list_copies",
			arguments: map[string]any{"path": "~/ck3/game/common/traits/00_traits.txt"},
			want: "The game reads ~/feasts/common/traits/00_traits.txt, of Feasts.\nIt does not read " +
				"~/ck3/game/common/traits/00_traits.txt, of the game: Feasts has a file at the same path later in the load " +
				"order, and the game reads that one.",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, isError := callTool(t, client, home, test.tool, test.arguments)
			if got != test.want || isError != test.wantErr {
				t.Errorf("%s(%v) = %q, an error: %t, want %q, %t", test.tool, test.arguments, got, isError, test.want, test.wantErr)
			}
		})
	}
}

func TestService_addViewImage(t *testing.T) {
	service, home := makeService(t, nil)

	var content bytes.Buffer
	if err := png.Encode(&content, image.NewNRGBA(image.Rect(0, 0, 3136, 10))); err != nil {
		t.Fatalf("encode a picture: %v", err)
	}
	path := writeFile(t, home, modID+"/wide.png", content.String())

	called, err := connect(t, service).CallTool(t.Context(), &sdk.CallToolParams{
		Name: "view_image", Arguments: map[string]any{"path": path},
	})
	if err != nil {
		t.Fatalf("call view_image: %v", err)
	}
	answer, ok := called.Content[0].(*sdk.ImageContent)
	if !ok {
		t.Fatalf("view_image answered %+v, want a picture", called.Content[0])
	}

	picture, err := png.DecodeConfig(bytes.NewReader(answer.Data))
	if err != nil {
		t.Fatalf("decode the picture: %v", err)
	}
	if picture.Width != 1568 || answer.MIMEType != "image/png" {
		t.Errorf("view_image gives a picture %d wide as %s, want 1568 as image/png", picture.Width, answer.MIMEType)
	}
	if files.IsFile(path + ".png") {
		t.Error("view_image wrote a file")
	}
}
