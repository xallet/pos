package runtimeinstall

import (
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

type Publication struct {
	Path    string `json:"path"`
	Created bool   `json:"created"`
}

// Publish stages and publishes a complete definition without replacing any
// existing file. The caller selects and creates the installation directory.
// It does not register or start the service. Filesystems without hard-link
// support fail closed instead of falling back to an overwriting rename.
func Publish(c Config, directory string) (Publication, error) {
	definition, err := Render(c)
	if err != nil {
		return Publication{}, err
	}
	if !filepath.IsAbs(directory) {
		return Publication{}, errors.New("service directory must be absolute")
	}
	info, err := os.Lstat(directory)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return Publication{}, errors.New("service directory must be an existing non-symlink directory")
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return Publication{}, errors.New("cannot open service directory")
	}
	defer root.Close()
	openedDirectory, err := root.Stat(".")
	if err != nil || !os.SameFile(info, openedDirectory) {
		return Publication{}, errors.New("service directory changed during inspection")
	}
	if runtime.GOOS != "windows" && openedDirectory.Mode().Perm()&0022 != 0 {
		return Publication{}, errors.New("service directory must not be writable by other users")
	}
	result := Publication{Path: filepath.Join(directory, definition.Name)}
	if _, err := root.Lstat(definition.Name); err == nil {
		return result, identicalDefinition(root, definition)
	} else if !os.IsNotExist(err) {
		return Publication{}, errors.New("cannot inspect existing service definition")
	}
	temporary := ".xallet-service-" + rand.Text()
	file, err := root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return Publication{}, errors.New("cannot stage service definition")
	}
	defer root.Remove(temporary)
	if _, err := io.WriteString(file, definition.Content); err != nil {
		file.Close()
		return Publication{}, errors.New("cannot write service definition")
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return Publication{}, errors.New("cannot sync staged service definition")
	}
	if err := file.Close(); err != nil {
		return Publication{}, errors.New("cannot close staged service definition")
	}
	if err := root.Link(temporary, definition.Name); err != nil {
		if os.IsExist(err) {
			return result, identicalDefinition(root, definition)
		}
		return Publication{}, errors.New("cannot publish service definition without replacement")
	}
	result.Created = true
	return result, nil
}

func identicalDefinition(root *os.Root, definition Definition) error {
	info, err := root.Lstat(definition.Name)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("existing service definition is not a regular file")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0022 != 0 {
		return errors.New("existing service definition is writable by other users")
	}
	file, err := root.Open(definition.Name)
	if err != nil {
		return errors.New("cannot read existing service definition")
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return errors.New("service definition changed during inspection")
	}
	value, err := io.ReadAll(io.LimitReader(file, int64(len(definition.Content))+1))
	if err != nil || string(value) != definition.Content {
		return errors.New("different service definition already exists; explicit replacement is required")
	}
	return nil
}
