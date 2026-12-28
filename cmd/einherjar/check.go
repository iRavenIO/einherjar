package main

import (
	"errors"
	"flag"
	"slices"

	"github.com/iRavenIO/einherjar/layers"
	"github.com/iRavenIO/einherjar/profile"
)

func checkCommand(c *call, _ *flag.FlagSet) func() error {
	return func() error {
		var found findings
		count := 1
		switch len(c.args) {
		case 0:
			var err error
			if found, count, err = c.checkAll(); err != nil {
				return err
			}
		case 1:
			found = inFolder(c.args[0], profile.Check(c.args[0])...)
			if layer, err := profile.Read(c.args[0]); err == nil && len(found) == 0 {
				if _, err := c.checkSkills(c.args[0], layer.Skills); errors.As(err, &found) {
					break
				} else if err != nil {
					return err
				}
			}
		default:
			return wrong{"give one folder, or none for all profiles and bases"}
		}
		if len(found) > 0 {
			return found
		}
		if c.json {
			return c.printJSON(findings{})
		}
		c.printf("No fault in %d folders.\n", count)
		return nil
	}
}

func (c *call) checkAll() (findings, int, error) {
	var found findings
	var bases []*profile.Layer
	count := 0
	for _, part := range []struct {
		folder string
		kind   profile.Kind
	}{{c.bases(), profile.KindBase}, {c.profiles(), profile.KindProfile}} {
		folders, err := foldersIn(part.folder)
		if err != nil {
			return nil, 0, err
		}
		count += len(folders)
		for _, folder := range folders {
			layer, err := readLayer(folder, part.kind)
			if faults, ok := errors.AsType[findings](err); ok {
				found = append(found, faults...)
			} else if err != nil {
				return nil, 0, err
			} else {
				if _, err := c.checkSkills(folder, layer.Skills); err != nil {
					faults, ok := errors.AsType[findings](err)
					if !ok {
						return nil, 0, err
					}
					found = append(found, faults...)
				}
				if layer.Kind == profile.KindBase {
					bases = append(bases, layer)
				}
			}
		}
	}
	if count == 0 {
		return nil, 0, wrong{"there is nothing below profiles/ and bases/ here"}
	}
	// The bound of the bases does not depend on a profile.
	if _, err := layers.Merge(bases, &profile.Layer{Kind: profile.KindProfile}, nil); err != nil {
		if faults, ok := errors.AsType[findings](asFinding(err, c.bases(), "")); ok {
			found = slices.Concat(found, faults)
		}
	}
	return found, count, nil
}
