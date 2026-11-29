//go:build !windows && (!darwin || !cgo)

package sessionvault

import (
	"io"
	"os"
)

func lockProfile(string) (io.Closer, error)                { return nil, ErrUnavailable }
func openStore(string) (Store, error)                      { return nil, ErrUnavailable }
func openModelStore(string) (Store, error)                 { return nil, ErrUnavailable }
func openDiscordSourceStore(string) (Store, error)         { return nil, ErrUnavailable }
func openXSourceStore(string) (Store, error)               { return nil, ErrUnavailable }
func privateProfileFile(_ *os.File, info os.FileInfo) bool { return info.Mode().Perm()&0o077 == 0 }
