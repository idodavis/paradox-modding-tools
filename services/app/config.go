package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"paradox-modding-tools/internal/files"
	"paradox-modding-tools/internal/install"
)

// Folders are the folders PMT keeps its own files in.
type Folders struct {
	Config string

	// Cache holds what PMT can make again.
	Cache string

	// Patches holds what PMT kept of the game versions this computer has had, which nothing can
	// make again.
	Patches string

	// Trash holds the files the user deleted, until PMT next starts.
	Trash string
}

// ResolveFolders returns PMT's folders in the user's own config and cache folders. It makes none.
func ResolveFolders() (Folders, error) {
	const name = "paradox-modding-tools"

	config, configErr := os.UserConfigDir()
	cache, cacheErr := os.UserCacheDir()
	if err := errors.Join(configErr, cacheErr); err != nil {
		return Folders{}, err
	}

	return Folders{
		Config:  filepath.Join(config, name),
		Cache:   filepath.Join(cache, name, "cache"),
		Patches: filepath.Join(config, name, "patches"),
		Trash:   filepath.Join(cache, name, "trash"),
	}, nil
}

// A Config is what config.json holds.
type Config struct {
	Installs   []Install   `json:"installs"`
	Workspaces []Workspace `json:"workspaces"`

	// Settings holds the value of each setting the user set for the whole app, by the setting's
	// key.
	Settings map[string]any `json:"settings"`
}

// A ConfigSection is a part of the config that changes by itself. The zero ConfigSection is all of
// it.
type ConfigSection string

// The sections of the config.
const (
	SectionInstalls   ConfigSection = "installs"
	SectionWorkspaces ConfigSection = "workspaces"
	SectionSettings   ConfigSection = "settings"
)

// LookupInstall returns the install with an id, and an error where none has it.
func (c *Config) LookupInstall(id string) (*Install, error) {
	position := slices.IndexFunc(c.Installs, func(kept Install) bool { return kept.ID == id })
	if position < 0 {
		return nil, fmt.Errorf("PMT has no install %q", id)
	}

	return &c.Installs[position], nil
}

// LookupWorkspace returns the workspace with an id, and an error where none has it.
func (c *Config) LookupWorkspace(id string) (*Workspace, error) {
	position := slices.IndexFunc(c.Workspaces, func(workspace Workspace) bool { return workspace.ID == id })
	if position < 0 {
		return nil, fmt.Errorf("PMT has no workspace %q", id)
	}

	return &c.Workspaces[position], nil
}

// An Install is a game install the user has added.
type Install struct {
	ID     string     `json:"id"`
	Game   install.ID `json:"game"`
	Name   string     `json:"name"`
	Folder string     `json:"folder"`

	// Version is the version PMT last found in the folder, and ScannedAt when it last read the
	// game's files, the zero time for never.
	Version   install.Version `json:"version"`
	ScannedAt time.Time       `json:"scannedAt"`
}

// A Workspace is a game install and the mods the user works on, or with, in their load order.
type Workspace struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	InstallID string `json:"installId"`
	Mods      []Mod  `json:"mods"`

	// AgentFolder is the folder the workspace's agents start in. It is "" until the user picks one
	// or PMT makes it.
	AgentFolder string `json:"agentFolder"`

	// AgentFolderColor and GameColor are origin colors, as a Mod's, and "" for the app's own.
	AgentFolderColor string `json:"agentFolderColor"`
	GameColor        string `json:"gameColor"`

	// IgnoredPairs are the pairs of mods, by id, whose conflicts with each other are ignored.
	IgnoredPairs [][2]string `json:"ignoredPairs"`

	// Settings holds the value of each setting the user set for the workspace, by the setting's
	// key.
	Settings map[string]any `json:"settings"`
}

// LanguageSetting is the key of the setting that holds the language a workspace's game and mods are
// read in.
const LanguageSetting = "workspace.language"

// ReadSetting returns the value the user set for the setting with a key, and the given default
// where they set none or what is kept is no such value.
func ReadSetting[T any](settings map[string]any, key string, defaultValue T) T {
	kept, ok := settings[key]
	if !ok {
		return defaultValue
	}

	// The config is decoded with no type for a value, so that a number is a float64 and a list one
	// of any.
	var value T
	content, err := json.Marshal(kept)
	if err != nil || json.Unmarshal(content, &value) != nil {
		return defaultValue
	}

	return value
}

// LookupMod returns the workspace's mod with an id, and an error where none has it.
func (w *Workspace) LookupMod(id string) (*Mod, error) {
	position := slices.IndexFunc(w.Mods, func(mod Mod) bool { return mod.ID == id })
	if position < 0 {
		return nil, fmt.Errorf("the workspace has no mod %q", id)
	}

	return &w.Mods[position], nil
}

// A Mod is what the user says of one mod of a workspace. What the mod says of itself is in its
// descriptor.
type Mod struct {
	ID     string `json:"id"`
	Folder string `json:"folder"`

	// Color is the mod's origin color: one of the app's own, o1 to o16, or a CSS color.
	Color string `json:"color"`

	// Eras and Months are how the mod counts its years and names its twelve months, each empty for
	// the game's own way.
	Eras   []Era    `json:"eras"`
	Months []string `json:"months"`

	// WorkshopID is the id of its Workshop item, and "" where it has none.
	WorkshopID string `json:"workshopId"`

	// GameVersion is the version the mod is made for, where its descriptor names none.
	GameVersion install.Version `json:"gameVersion"`

	// IsExternal is whether it is someone else's, which PMT never changes, and IsIgnored whether
	// what it and the other mods do to each other is left out of a report.
	IsExternal bool `json:"isExternal"`
	IsIgnored  bool `json:"isIgnored"`
}

// An Era is a stretch of a mod's years, from the one it begins in.
type Era struct {
	Name string `json:"name"`
	Year int    `json:"year"`
}

// A ConfigFile keeps the config and its file the same. It is safe for use by several goroutines.
type ConfigFile struct {
	app  *application.App
	path string

	// readError is why the file could not be read. The file is then never written, so that what
	// the user had is not lost.
	readError error

	config atomic.Pointer[Config]
	mu     sync.Mutex // held by the one edit that is made
}

// OpenConfig reads the config at a path. A file that is not there is an empty config, as the first
// time PMT runs, and so is one that cannot be read.
func OpenConfig(app *application.App, path string) *ConfigFile {
	c := &ConfigFile{app: app, path: path}

	config := &Config{}
	content, err := os.ReadFile(path)
	if err == nil {
		err = json.Unmarshal(content, config)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		config, c.readError = &Config{}, fmt.Errorf("config.json could not be read, so PMT keeps no change to it: %w", err)
	}

	c.config.Store(config)

	return c
}

// Config returns the config as it is now. Others read the same one, so the caller changes nothing
// in it.
func (c *ConfigFile) Config() *Config { return c.config.Load() }

// Edit changes the config and writes it, and then sends EventConfigChanged with the section. The
// function it is given changes a copy, so where that or the writing fails the config stays as it
// was. It returns an error where the file could not be read.
func (c *ConfigFile) Edit(section ConfigSection, edit func(config *Config) error) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.readError != nil {
		return c.readError
	}

	edited := &Config{}
	content, err := json.Marshal(c.config.Load())
	if err != nil {
		return err
	}
	if err := json.Unmarshal(content, edited); err != nil {
		return err
	}

	if err := edit(edited); err != nil {
		return err
	}

	content, err = json.MarshalIndent(edited, "", "  ")
	if err != nil {
		return err
	}
	if err := files.WriteContent(c.path, append(content, '\n')); err != nil {
		return err
	}

	c.config.Store(edited)
	c.app.Event.Emit(EventConfigChanged, section)

	return nil
}
