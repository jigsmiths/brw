package info

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jigsmiths/brw/internal/api"
	"github.com/jigsmiths/brw/internal/caskroom"
	"github.com/jigsmiths/brw/internal/outdated"
	"github.com/jigsmiths/brw/internal/platform"
)

// caskJSONKeys is the order of brew's cask JSON.
var caskJSONKeys = []string{
	"token", "full_token", "old_tokens", "tap", "name", "desc", "homepage", "url", "url_specs", "version",
	"autobump", "no_autobump_message", "skip_livecheck", "installed", "installed_time", "bundle_version",
	"bundle_short_version", "pinned", "pinned_version", "outdated", "sha256", "artifacts", "caveats",
	"caveats_rosetta", "depends_on", "conflicts_with", "container", "rename", "auto_updates", "deprecated",
	"deprecation_date", "deprecation_reason", "deprecation_replacement_formula", "deprecation_replacement_cask",
	"deprecate_args", "disabled", "disable_date", "disable_reason", "disable_replacement_formula",
	"disable_replacement_cask", "disable_args", "tap_git_head", "languages", "ruby_source_path",
	"ruby_source_checksum",
}

// apiOnlyKeys are in the cask API but not in brew's JSON.
var apiOnlyKeys = []string{"variations", "analytics", "generated_date", "supported_platforms"}

const defaultAppDir = "/Applications"

func CaskJSON(c *api.Cask, env CaskEnv) (json.RawMessage, error) {
	raw, ok := c.Raw()
	if !ok {
		return nil, fmt.Errorf("%s: the cask has no JSON to print", c.Token)
	}
	tag, err := platform.Tag(env.Host)
	if err != nil {
		return nil, err
	}
	env.Outdated.Tag = tag
	o, err := parseObject(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", c.Token, err)
	}
	if variations, ok := o.vals["variations"]; ok {
		var byTag map[string]json.RawMessage
		if err := json.Unmarshal(variations, &byTag); err != nil {
			return nil, fmt.Errorf("%s variations: %w", c.Token, err)
		}
		if v, ok := byTag[tag]; ok {
			override, err := parseObject(v)
			if err != nil {
				return nil, fmt.Errorf("%s variation %s: %w", c.Token, tag, err)
			}
			for _, k := range override.keys {
				o.set(k, override.vals[k])
			}
		}
	}
	for _, k := range apiOnlyKeys {
		o.delete(k)
	}
	if err := o.fillTapKeys(c); err != nil {
		return nil, err
	}

	cask, err := c.ForTag(tag)
	if err != nil {
		return nil, err
	}
	ic, installed := env.installed(cask)
	if installed && ic.Tap != "" && ic.Tap != cask.Tap {
		return nil, fmt.Errorf("%s: %w", cask.Token, ErrOtherTap)
	}
	appDir := defaultAppDir
	state := map[string]any{
		"installed": nil, "installed_time": nil, "bundle_version": nil, "bundle_short_version": nil,
		"pinned": false, "pinned_version": nil, "outdated": false,
	}
	if installed {
		appDir = caskroom.AppDir(env.Prefix, ic.Token)
		state["installed"] = ic.Version
		if t, ok := ic.InstalledTime(); ok {
			state["installed_time"] = t
		}
		if version, pinned := caskroom.Pinned(env.Prefix, ic.Token); pinned {
			state["pinned"], state["pinned_version"] = true, version
		}
		state["outdated"] = env.isOutdated(ic)
	}
	short, long := outdated.AppBundle(cask, appDir, env.Outdated)
	state["bundle_version"], state["bundle_short_version"] = nullable(long), nullable(short)
	for k, v := range state {
		if err := o.setValue(k, v); err != nil {
			return nil, err
		}
	}

	for _, k := range []string{"artifacts", "caveats"} {
		if v, ok := o.vals[k]; ok {
			o.vals[k] = expandCaskPaths(v, env.Prefix, appDir)
		}
	}
	return o.ordered(caskJSONKeys).MarshalJSON()
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (o *object) fillTapKeys(c *api.Cask) error {
	oldTokens := c.OldTokens
	if oldTokens == nil {
		oldTokens = []string{}
	}
	for _, kv := range []struct {
		key string
		val any
	}{
		{"full_token", c.FullToken},
		{"old_tokens", oldTokens},
		{"tap", c.Tap},
		{"deprecate_args", nil},
		{"disable_args", nil},
		{"tap_git_head", nullable(c.TapGitHead)},
		{"ruby_source_path", c.RubySourcePath},
		{"ruby_source_checksum", c.RubySourceChecksum},
	} {
		if _, ok := o.vals[kv.key]; ok {
			continue
		}
		if err := o.setValue(kv.key, kv.val); err != nil {
			return err
		}
	}
	return nil
}

func (o *object) ordered(want []string) *object {
	out := &object{vals: map[string]json.RawMessage{}}
	for _, k := range want {
		if v, ok := o.vals[k]; ok {
			out.set(k, v)
		}
	}
	for _, k := range o.keys {
		if !slices.Contains(want, k) {
			out.set(k, o.vals[k])
		}
	}
	return out
}

// expandCaskPaths: brew's JSON has real paths where the API has $APPDIR and $HOMEBREW_PREFIX.
func expandCaskPaths(raw json.RawMessage, prefix, appDir string) json.RawMessage {
	escape := func(s string) string {
		b, _ := marshal(s)
		return string(b[1 : len(b)-1])
	}
	return json.RawMessage(strings.NewReplacer("$HOMEBREW_PREFIX", escape(prefix), "$APPDIR", escape(appDir)).Replace(string(raw)))
}
