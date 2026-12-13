package rex

import (
	"errors"
	"os"
	"path/filepath"
)

const (
	macAppBinary = "/Applications/Rex.app/Contents/Helpers/Rex Server.rex/Contents/MacOS/rex"

	// macServerBinary is the running server's own copy, which the macOS app
	// stages under HOME.
	macServerBinary  = "Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex"
	macBetaAppBinary = "/Applications/Rex Beta.app/Contents/Helpers/Rex Server.rex/Contents/MacOS/rex"
)

// ErrNoBinary means no rex binary was found anywhere FindBinary looks.
var ErrNoBinary = errors.New("no rex binary in REX_BIN_DIR, PATH or " + macAppBinary)

// FindBinary returns the rex binary to run, preferring the one that matches
// the running server, which can be older than the app's. REX_BIN_DIR names it
// in a pane. An init.lua action has neither REX_BIN_DIR nor rex on PATH, so
// the server's staged copy comes next, ahead of app bundles that get renamed.
func FindBinary(getenv func(string) string) (string, error) {
	return findBinary(getenv, macAppBinary, macBetaAppBinary)
}

func findBinary(getenv func(string) string, appBinaries ...string) (string, error) {
	var candidates []string
	if dir := getenv("REX_BIN_DIR"); dir != "" {
		candidates = append(candidates, filepath.Join(dir, "rex"))
	}
	for _, dir := range filepath.SplitList(getenv("PATH")) {
		if dir != "" {
			candidates = append(candidates, filepath.Join(dir, "rex"))
		}
	}
	if home := getenv("HOME"); home != "" {
		candidates = append(candidates, filepath.Join(home, macServerBinary))
	}
	candidates = append(candidates, appBinaries...)
	for _, path := range candidates {
		if isExecutable(path) {
			return path, nil
		}
	}
	return "", ErrNoBinary
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0
}
