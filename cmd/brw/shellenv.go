package main

import (
	"os"
	"path/filepath"
	"strings"
)

// shellenvCommand is brew's shellenv.sh: export statements for the shell named by the argument, else the
// parent process, else $SHELL. The shell argument is not validated; an unknown shell gets POSIX exports.
func shellenvCommand(e *env, args []string) error {
	loc := e.locations()
	bin, sbin := filepath.Join(loc.prefix, "bin"), filepath.Join(loc.prefix, "sbin")
	if strings.HasPrefix(os.Getenv("PATH")+":", bin+":"+sbin+":") {
		return nil
	}
	name := ""
	if len(args) > 0 {
		name = args[0]
	}
	if name == "" {
		name = e.sys.parentProcessName()
	}
	if name == "" {
		name = filepath.Base(os.Getenv("SHELL"))
	}
	v := shellenvValues{prefix: loc.prefix, cellar: loc.cellar, repository: loc.repository}
	switch name {
	case "fish", "-fish":
		return e.println(v.fish()...)
	case "csh", "-csh", "tcsh", "-tcsh":
		return e.println(v.csh()...)
	case "pwsh", "-pwsh", "pwsh-preview", "-pwsh-preview":
		return e.println(v.pwsh()...)
	}
	return e.println(v.posix(name == "zsh" || name == "-zsh")...)
}

type shellenvValues struct{ prefix, cellar, repository string }

func (v shellenvValues) fish() []string {
	return []string{
		`set --global --export HOMEBREW_PREFIX "` + v.prefix + `";`,
		`set --global --export HOMEBREW_CELLAR "` + v.cellar + `";`,
		`set --global --export HOMEBREW_REPOSITORY "` + v.repository + `";`,
		`fish_add_path --global --move --path "` + v.prefix + `/bin" "` + v.prefix + `/sbin";`,
		`if test -n "$MANPATH"; set --global --export MANPATH (string replace --regex '^:*(.*?):*$' ':$1' -- "$MANPATH"); end;`,
		`if not set --query INFOPATH; set INFOPATH ''; end; set --global --export INFOPATH "` + v.prefix + `/share/info" $INFOPATH;`,
	}
}

func (v shellenvValues) csh() []string {
	return []string{
		`setenv HOMEBREW_PREFIX ` + v.prefix + `;`,
		`setenv HOMEBREW_CELLAR ` + v.cellar + `;`,
		`setenv HOMEBREW_REPOSITORY ` + v.repository + `;`,
		`setenv PATH "` + v.prefix + `/bin:` + v.prefix + `/sbin:$PATH";`,
		`test ${?MANPATH} -eq 1 && test -n "${MANPATH}" && setenv MANPATH :` + "`" + `printf '%s' "${MANPATH}" | /usr/bin/sed -e 's/^:*//' -e 's/:*$//'` + "`;",
		`test ${?INFOPATH} -eq 1 || setenv INFOPATH '';`,
		`setenv INFOPATH "` + v.prefix + `/share/info:${INFOPATH}";`,
	}
}

func (v shellenvValues) pwsh() []string {
	set := func(name, value string) string {
		return `[System.Environment]::SetEnvironmentVariable('` + name + `','` + value + `',[System.EnvironmentVariableTarget]::Process)`
	}
	return []string{
		set("HOMEBREW_PREFIX", v.prefix),
		set("HOMEBREW_CELLAR", v.cellar),
		set("HOMEBREW_REPOSITORY", v.repository),
		`[System.Environment]::SetEnvironmentVariable('PATH',$('` + v.prefix + `/bin:` + v.prefix + `/sbin:'+$ENV:PATH),[System.EnvironmentVariableTarget]::Process)`,
		`if (${ENV:MANPATH}) { [System.Environment]::SetEnvironmentVariable('MANPATH',(':'+${ENV:MANPATH}.Trim(':')),[System.EnvironmentVariableTarget]::Process) }`,
		`[System.Environment]::SetEnvironmentVariable('INFOPATH',('` + v.prefix + `/share/info:'+${ENV:INFOPATH}),[System.EnvironmentVariableTarget]::Process)`,
	}
}

func (v shellenvValues) posix(zsh bool) []string {
	lines := []string{
		`export HOMEBREW_PREFIX="` + v.prefix + `";`,
		`export HOMEBREW_CELLAR="` + v.cellar + `";`,
		`export HOMEBREW_REPOSITORY="` + v.repository + `";`,
	}
	if zsh {
		lines = append(lines, `fpath[1,0]="`+v.prefix+`/share/zsh/site-functions";`, `export FPATH;`)
	}
	return append(lines,
		`export PATH="`+v.prefix+`/bin:`+v.prefix+`/sbin${PATH+:$PATH}";`,
		`[ -z "${MANPATH-}" ] || { export MANPATH="${MANPATH%"${MANPATH##*[!:]}"}"; export MANPATH=":${MANPATH#"${MANPATH%%[!:]*}"}"; };`,
		`export INFOPATH="`+v.prefix+`/share/info:${INFOPATH:-}";`,
	)
}
