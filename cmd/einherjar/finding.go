package main

import (
	"errors"
	"path/filepath"
	"strconv"

	"github.com/iRavenIO/einherjar/layers"
	"github.com/iRavenIO/einherjar/place"
	"github.com/iRavenIO/einherjar/profile"
	"github.com/iRavenIO/einherjar/trial"
)

// finding is one fault as the command prints it.
type finding struct {
	Code    string `json:"code"`
	File    string `json:"file,omitempty"`
	Line    int    `json:"line,omitzero"`
	Message string `json:"message"`
}

func (f finding) String() string {
	place := f.File
	if f.Line > 0 {
		place += ":" + strconv.Itoa(f.Line)
	}
	if place != "" {
		place = " " + place
	}
	return printable(f.Code + place + ": " + f.Message)
}

type findings []finding

func (f findings) Error() string {
	if len(f) == 0 {
		return "no faults"
	}
	return f[0].String()
}

// inFolder names the folder of the layer in its faults.
func inFolder(folder string, faults ...*profile.Fault) findings {
	var found findings
	for _, f := range faults {
		found = append(found, finding{f.Code, filepath.Join(folder, f.File), f.Line, f.Message})
	}
	return found
}

// asFinding names the file that a fault of the merge or of the place is about.
func asFinding(err error, bases, person string) error {
	var merge *layers.Fault
	if errors.As(err, &merge) {
		file, message := person, merge.Message
		if merge.Code == layers.CodeBasesLong {
			file = bases
		}
		if merge.Key != "" {
			message = merge.Key + ": " + message
		}
		return findings{{Code: merge.Code, File: file, Message: message}}
	}
	var placing *place.Fault
	if errors.As(err, &placing) {
		return findings{{Code: placing.Code, File: placing.Path, Message: placing.Message}}
	}
	var trying *trial.Fault
	if errors.As(err, &trying) {
		return findings{{Code: trying.Code, Message: trying.Message}}
	}
	return err
}
