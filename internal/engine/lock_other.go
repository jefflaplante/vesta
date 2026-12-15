//go:build !unix

package engine

import (
	"errors"
	"os"
	"time"
)

// lockDir takes the lock by creating the lock file exclusively, waiting up
// to 30 seconds for another holder. Systems with flock use it instead.
func lockDir(path string) (func(), error) {
	deadline := time.Now().Add(30 * time.Second)
	for {
		f, err := os.OpenFile(path+".held", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			return func() { os.Remove(path + ".held") }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		if time.Now().After(deadline) {
			return nil, errors.New("the state directory is locked by another vesta")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
