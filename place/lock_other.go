//go:build !linux && !darwin

package place

import "errors"

func lock(string) (free func(), err error) {
	return nil, errors.New("this library writes on Linux and on a Mac only, since two calls could disturb each other here")
}
