package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/alchemmist/lazy-tmux/internal/store"
)

var (
	errUnknownConfigKeys = errors.New("unknown keys")
	errNoConfigPath      = errors.New(
		"could not determine a config path (pass --path or set $HOME)",
	)
	errConfigExists                = errors.New("already exists (use --force to overwrite)")
	errInvalidPattern              = errors.New("invalid regular expression")
	ErrInvalidTheme                = errors.New("invalid theme")
	errInvalidNavigationModifier   = errors.New("must be command or control")
	errDuplicateNavigationModifier = errors.New("duplicate modifier")
)

type Config struct {
	TmuxBin        string
	DataDir        string
	Theme          string
	SaveInterval   time.Duration
	RestoreTimeout time.Duration
	Scrollback     ScrollbackConfig
	Integrations   IntegrationsConfig
	SessionPicker  SessionPickerConfig

	RestoreAllowlist []string

	RestoreDenylist []string
}

type ScrollbackConfig struct {
	Enabled bool
	Lines   int
}

type IntegrationsConfig struct {
	Enabled bool
	Codex   AgentIntegrationConfig
	Pi      AgentIntegrationConfig
	Claude  ClaudeIntegrationConfig
	Antex   AntexIntegrationConfig
}

type ClaudeIntegrationConfig struct {
	Enabled bool
	Home    string
}

type AntexIntegrationConfig = AgentIntegrationConfig

type AgentIntegrationConfig struct {
	Enabled    bool
	Home       string
	SessionDir string
}

type SessionPickerConfig struct {
	NavigationModifiers []string
}

const (
	defaultTmuxBin        = "tmux"
	defaultSaveInterval   = 5 * time.Minute
	defaultRestoreTimeout = time.Second
	defaultClaudeHome     = "~/.claude"
	defaultAntexHome      = "~/.antex"
	DefaultTheme          = "dark"
	ModifierCommand       = "command"
	ModifierControl       = "control"

	DefaultScrollbackLines = 5000
)

func Default() Config {
	return Config{
		TmuxBin:        defaultTmuxBin,
		DataDir:        store.DefaultDataDir(),
		Theme:          DefaultTheme,
		SaveInterval:   defaultSaveInterval,
		RestoreTimeout: defaultRestoreTimeout,
		Scrollback: ScrollbackConfig{
			Enabled: false,
			Lines:   DefaultScrollbackLines,
		},
		Integrations: IntegrationsConfig{
			Enabled: true,
			Codex:   AgentIntegrationConfig{Enabled: true, Home: "~/.codex", SessionDir: ""},
			Pi: AgentIntegrationConfig{
				Enabled:    true,
				Home:       piHome(),
				SessionDir: os.Getenv("PI_CODING_AGENT_SESSION_DIR"),
			},
			Claude: ClaudeIntegrationConfig{
				Enabled: true,
				Home:    defaultClaudeHome,
			},
			Antex: AntexIntegrationConfig{
				Enabled:    true,
				Home:       defaultAntexHome,
				SessionDir: "",
			},
		},
		SessionPicker: SessionPickerConfig{
			NavigationModifiers: []string{ModifierControl},
		},
	}
}

func DefaultConfigPath() string {
	if v := strings.TrimSpace(os.Getenv("LAZY_TMUX_CONFIG")); v != "" {
		return v
	}

	if v := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); v != "" {
		return filepath.Join(v, "lazy-tmux", "lazy-tmux.toml")
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	return filepath.Join(home, ".config", "lazy-tmux", "lazy-tmux.toml")
}

func Load() (Config, error) {
	return LoadFrom(DefaultConfigPath())
}

func LoadFrom(path string) (Config, error) {
	cfg := Default()

	if strings.TrimSpace(path) == "" {
		return cfg, nil
	}

	data, err := os.ReadFile(
		path,
	) // #nosec G304 -- config path is chosen by the user via flag/env by design
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return cfg, nil
		}

		return cfg, fmt.Errorf("read config %s: %w", path, err)
	}

	var file fileConfig

	meta, err := toml.Decode(string(data), &file) //nolint:musttag
	if err != nil {
		return cfg, fmt.Errorf("parse config %s: %w", path, err)
	}

	if undecoded := meta.Undecoded(); len(undecoded) > 0 {
		return cfg, fmt.Errorf("config %s: %w: %v", path, errUnknownConfigKeys, undecoded)
	}

	final := cfg.withFile(file)

	err = validateCommandPatterns(final)
	if err != nil {
		return cfg, fmt.Errorf("config %s: %w", path, err)
	}
	err = validateSessionPicker(final.SessionPicker)
	if err != nil {
		return cfg, fmt.Errorf("config %s: %w", path, err)
	}

	return final, nil
}

func validateSessionPicker(cfg SessionPickerConfig) error {
	seen := make(map[string]struct{}, len(cfg.NavigationModifiers))
	for _, modifier := range cfg.NavigationModifiers {
		modifier = strings.ToLower(strings.TrimSpace(modifier))
		if modifier != ModifierCommand && modifier != ModifierControl {
			return fmt.Errorf(
				"session_picker.navigation_modifiers %q: %w",
				modifier,
				errInvalidNavigationModifier,
			)
		}
		if _, ok := seen[modifier]; ok {
			return fmt.Errorf(
				"session_picker.navigation_modifiers %q: %w",
				modifier,
				errDuplicateNavigationModifier,
			)
		}
		seen[modifier] = struct{}{}
	}

	return nil
}

func validateCommandPatterns(cfg Config) error {
	if !IsValidTheme(cfg.Theme) {
		return fmt.Errorf("theme %q: %w (want dark or light)", cfg.Theme, ErrInvalidTheme)
	}

	lists := map[string][]string{
		"restore_allowlist": cfg.RestoreAllowlist,
		"restore_denylist":  cfg.RestoreDenylist,
	}

	for key, list := range lists {
		for _, entry := range list {
			trimmed := strings.TrimSpace(entry)
			if trimmed == "" {
				continue
			}

			_, err := regexp.Compile(trimmed)
			if err != nil {
				return fmt.Errorf("%s %q: %w: %w", key, entry, errInvalidPattern, err)
			}
		}
	}

	return nil
}

type fileConfig struct {
	TmuxBin          *string               `toml:"tmux_bin"`
	DataDir          *string               `toml:"data_dir"`
	Theme            *string               `toml:"theme"`
	SaveInterval     *duration             `toml:"save_interval"`
	RestoreTimeout   *duration             `toml:"restore_timeout"`
	RestoreAllowlist *[]string             `toml:"restore_allowlist"`
	RestoreDenylist  *[]string             `toml:"restore_denylist"`
	Scrollback       *fileScrollbackConf   `toml:"scrollback"`
	Integrations     *fileIntegrationsConf `toml:"integrations"`
	SessionPicker    *fileSessionPicker    `toml:"session_picker"`
}

type fileSessionPicker struct {
	NavigationModifiers *[]string `toml:"navigation_modifiers"`
}

type fileScrollbackConf struct {
	Enabled *bool `toml:"enabled"`
	Lines   *int  `toml:"lines"`
}

type fileIntegrationsConf struct {
	Enabled *bool `toml:"enabled"`
	Codex   *fileAgentIntegration
	Pi      *fileAgentIntegration  `toml:"pi"`
	Claude  *fileClaudeIntegration `toml:"claude"`
	Antex   *fileAntexIntegration  `toml:"antex"`
}

type fileClaudeIntegration struct {
	Enabled *bool   `toml:"enabled"`
	Home    *string `toml:"home"`
}

type fileAntexIntegration = fileAgentIntegration

type fileAgentIntegration struct {
	Enabled    *bool   `toml:"enabled"`
	Home       *string `toml:"home"`
	SessionDir *string `toml:"session_dir"`
}

func (cfg Config) withFile(file fileConfig) Config {
	if file.TmuxBin != nil {
		cfg.TmuxBin = ExpandHome(*file.TmuxBin)
	}

	if file.DataDir != nil {
		cfg.DataDir = ExpandHome(*file.DataDir)
	}

	if file.Theme != nil {
		cfg.Theme = strings.ToLower(strings.TrimSpace(*file.Theme))
	}

	if file.SaveInterval != nil {
		cfg.SaveInterval = file.SaveInterval.Duration
	}

	if file.RestoreTimeout != nil {
		cfg.RestoreTimeout = file.RestoreTimeout.Duration
	}

	if file.RestoreAllowlist != nil {
		allowlist := *file.RestoreAllowlist
		if allowlist == nil {
			allowlist = []string{}
		}

		cfg.RestoreAllowlist = allowlist
	}

	if file.RestoreDenylist != nil {
		cfg.RestoreDenylist = *file.RestoreDenylist
	}

	if file.Scrollback != nil {
		if file.Scrollback.Enabled != nil {
			cfg.Scrollback.Enabled = *file.Scrollback.Enabled
		}

		if file.Scrollback.Lines != nil {
			cfg.Scrollback.Lines = *file.Scrollback.Lines
		}
	}

	if file.Integrations != nil {
		cfg.Integrations = cfg.Integrations.withFile(*file.Integrations)
	}
	cfg.SessionPicker = cfg.SessionPicker.withFile(file.SessionPicker)

	return cfg
}

func (cfg SessionPickerConfig) withFile(file *fileSessionPicker) SessionPickerConfig {
	if file == nil || file.NavigationModifiers == nil {
		return cfg
	}

	modifiers := *file.NavigationModifiers
	cfg.NavigationModifiers = make([]string, 0, len(modifiers))
	for _, modifier := range modifiers {
		cfg.NavigationModifiers = append(
			cfg.NavigationModifiers,
			strings.ToLower(strings.TrimSpace(modifier)),
		)
	}

	return cfg
}

func IsValidTheme(theme string) bool {
	switch strings.ToLower(strings.TrimSpace(theme)) {
	case "dark", "light":
		return true
	default:
		return false
	}
}

// SetTheme updates only the top-level theme setting, preserving the user's
// comments and all other configuration. It is used by the picker and hooks.
func SetTheme(path, theme string) error {
	theme = strings.ToLower(strings.TrimSpace(theme))
	if !IsValidTheme(theme) {
		return fmt.Errorf("theme %q: %w (want dark or light)", theme, ErrInvalidTheme)
	}

	if strings.TrimSpace(path) == "" {
		path = DefaultConfigPath()
	}
	if strings.TrimSpace(path) == "" {
		return errNoConfigPath
	}

	data, err := os.ReadFile(path) // #nosec G304 -- path is user-selected config
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read config %s: %w", path, err)
	}

	contents := string(data)
	line := fmt.Sprintf("theme = %q", theme)
	re := regexp.MustCompile(`(?m)^theme\s*=\s*[^\n]*$`)
	if re.MatchString(contents) {
		contents = re.ReplaceAllString(contents, line)
	} else {
		contents = line + "\n\n" + contents
	}

	err = os.MkdirAll(filepath.Dir(path), 0o750)
	if err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	// #nosec G703 -- path is the user's explicit config path
	err = os.WriteFile(path, []byte(contents), 0o600)
	if err != nil {
		return fmt.Errorf("write config %s: %w", path, err)
	}

	return nil
}

func (ic IntegrationsConfig) withFile(file fileIntegrationsConf) IntegrationsConfig {
	if file.Enabled != nil {
		ic.Enabled = *file.Enabled
	}

	if file.Codex != nil {
		if file.Codex.Enabled != nil {
			ic.Codex.Enabled = *file.Codex.Enabled
		}
		if file.Codex.Home != nil {
			ic.Codex.Home = ExpandHome(*file.Codex.Home)
		}
	}
	if file.Pi != nil {
		if file.Pi.Enabled != nil {
			ic.Pi.Enabled = *file.Pi.Enabled
		}
		if file.Pi.Home != nil {
			ic.Pi.Home = ExpandHome(*file.Pi.Home)
		}
		if file.Pi.SessionDir != nil {
			ic.Pi.SessionDir = ExpandHome(*file.Pi.SessionDir)
		}
	}

	if file.Claude != nil {
		if file.Claude.Enabled != nil {
			ic.Claude.Enabled = *file.Claude.Enabled
		}

		if file.Claude.Home != nil {
			ic.Claude.Home = ExpandHome(*file.Claude.Home)
		}
	}

	if file.Antex != nil {
		if file.Antex.Enabled != nil {
			ic.Antex.Enabled = *file.Antex.Enabled
		}

		if file.Antex.Home != nil {
			ic.Antex.Home = ExpandHome(*file.Antex.Home)
		}
	}

	return ic
}

type duration struct {
	time.Duration
}

func (d *duration) UnmarshalText(text []byte) error {
	parsed, err := time.ParseDuration(string(text))
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", string(text), err)
	}

	d.Duration = parsed

	return nil
}

func ExpandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~"))
		}
	}

	return path
}

func piHome() string {
	if home := os.Getenv("PI_CODING_AGENT_DIR"); home != "" {
		return home
	}

	return "~/.pi/agent"
}
