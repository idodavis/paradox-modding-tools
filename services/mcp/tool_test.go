package mcp

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestTools(t *testing.T) {
	service, _ := makeService(t, nil)
	client := connect(t, service)

	var names []string
	for tool, err := range client.Tools(t.Context(), nil) {
		if err != nil {
			t.Fatalf("list the tools: %v", err)
		}
		names = append(names, tool.Name)
	}

	var want []string
	for _, tool := range service.ListTools() {
		want = append(want, tool.Name)
	}
	if !slices.Equal(names, slices.Sorted(slices.Values(want))) {
		t.Errorf("the server has the tools %q, want %q", names, want)
	}
}

// What an agent is told names tools alone, but for a few words of the games and of their files.
func TestTools_named(t *testing.T) {
	texts := []string{instructions, workflowGuide}
	for _, prompt := range prompts {
		texts = append(texts, prompt.Text)
	}
	for _, tool := range tools {
		texts = append(texts, tool.Description)
	}

	known := []string{"has_dlc", "my_key"}
	for _, tool := range tools {
		known = append(known, tool.Name)
	}

	for _, text := range texts {
		for _, name := range regexp.MustCompile(`\b[a-z]+(_[a-z]+)+\b`).FindAllString(text, -1) {
			if !slices.Contains(known, name) {
				t.Errorf("a text for agents names %s, which is no tool: %.60q", name, text)
			}
		}
	}
}

func TestJoinLines(t *testing.T) {
	tests := []struct {
		lines []string
		limit int
		want  string
	}{
		{limit: 2, want: ""},
		{lines: []string{"a", "b"}, limit: 2, want: "a\nb"},
		{lines: []string{"a", "b", "c"}, limit: 2, want: "a\nb\nThese are 2 of 3. Give a higher limit to see more."},
	}

	for _, test := range tests {
		if got := joinLines(test.lines, test.limit); got != test.want {
			t.Errorf("joinLines(%q, %d) = %q, want %q", test.lines, test.limit, got, test.want)
		}
	}
}

// connect returns a session of an agent with the service's server.
func connect(t *testing.T, service *Service) *sdk.ClientSession {
	t.Helper()

	serverEnd, clientEnd := sdk.NewInMemoryTransports()
	server, err := service.newServer().Connect(t.Context(), serverEnd, nil)
	if err != nil {
		t.Fatalf("connect the server: %v", err)
	}
	client, err := sdk.NewClient(&sdk.Implementation{Name: "test"}, nil).Connect(t.Context(), clientEnd, nil)
	if err != nil {
		t.Fatalf("connect the agent: %v", err)
	}
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("close the agent's session: %v", err)
		}
		if err := server.Wait(); err != nil {
			t.Errorf("end the server's session: %v", err)
		}
	})

	return client
}

// callTool returns a tool's answer in words, and whether it is an error. ~ stands for the folder of
// makeService in the arguments and in the answer, whose paths have forward slashes.
func callTool(
	t *testing.T, client *sdk.ClientSession, home, tool string, arguments map[string]any,
) (answer string, isError bool) {
	t.Helper()

	given := map[string]any{}
	for key, value := range arguments {
		if text, ok := value.(string); ok {
			value = strings.Replace(text, "~", home, 1)
		}
		given[key] = value
	}

	called, err := client.CallTool(t.Context(), &sdk.CallToolParams{Name: tool, Arguments: given})
	if err != nil {
		t.Fatalf("call %s: %v", tool, err)
	}
	text, ok := called.Content[0].(*sdk.TextContent)
	if !ok {
		t.Fatalf("%s answered with no text", tool)
	}

	return strings.ReplaceAll(strings.ReplaceAll(text.Text, home, "~"), `\`, "/"), called.IsError
}
