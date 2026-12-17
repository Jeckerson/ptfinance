// Package poppler is what the packages that start one of poppler-utils' programs have in common.
package poppler

import "os"

// Env is the environment they get: where to find programs, fonts and temporary files, and nothing else. The file they
// parse may come from a stranger, so they never see the caller's other variables.
func Env() []string {
	env := []string{}
	for _, k := range []string{"PATH", "HOME", "TMPDIR", "LANG", "LC_ALL", "XDG_CACHE_HOME", "FONTCONFIG_FILE", "FONTCONFIG_PATH", "SYSTEMROOT"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}
