//go:build !linux

package source

import "errors"

var errSystem = errors.New("system information is available on Linux only")

func readCounters() (counters, error) { return counters{}, errSystem }
func readSystem(*System) error        { return errSystem }
func diskUsage(string) (Disk, error)  { return Disk{}, errSystem }
