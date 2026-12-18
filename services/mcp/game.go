package mcp

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"paradox-modding-tools/internal/install"
	"paradox-modding-tools/services/visual"
)

type dlcRequest struct{}

// listDLC answers list_dlc.
func (s *Service) listDLC(dlcRequest) (string, error) {
	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return "", err
	}

	var names []string
	for _, dlc := range install.ListDLC(open.Install.Folder) {
		names = append(names, dlc.Name)
	}
	if len(names) == 0 {
		return "The game is installed with no DLC.", nil
	}

	return strings.Join(names, "\n"), nil
}

type coatRequest struct {
	pathRequest
	Line  int               `json:"line,omitempty" jsonschema:"a line of the coat; the file's first coat if left out"`
	Picks []visual.ListPick `json:"picks,omitempty" jsonschema:"the option to draw it with at each place where a value comes from a list; the likeliest if left out"`
}

// resolveCoat answers resolve_coat.
func (s *Service) resolveCoat(request coatRequest) (string, error) {
	_, place, err := s.findPlace(request.Path)
	if err != nil {
		return "", err
	}

	coat, err := s.visual.ResolveCoat(place.Path, request.Line, request.Picks)
	if err != nil {
		return "", err
	}
	content, err := json.Marshal(coat)

	return string(content), err
}

type launchRequest struct{}

// launchGame answers launch_game. The game runs on after the answer, and after PMT is closed.
func (s *Service) launchGame(launchRequest) (string, error) {
	// What keeps a game from starting is known at once, and a game that started closes far later.
	const wait = 3 * time.Second

	open, err := s.workspace.VerifyOpen()
	if err != nil {
		return "", err
	}

	closed := make(chan error, 1)
	go func() { closed <- s.workspace.LaunchGame(open.InstallID) }()

	select {
	case err := <-closed:
		if err == nil {
			err = errors.New("the game closed as soon as it started")
		}

		return "", err
	case <-time.After(wait):
		return "The game is starting, which takes a while.", nil
	}
}
