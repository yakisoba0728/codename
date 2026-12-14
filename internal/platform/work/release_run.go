package work

import "encoding/binary"

// ReleaseRunID derives the CODENAME_RELEASE_RUN_ID of a release command run
// from its ledger position (D-055 5): an application revision and its run
// number. An automatic retry keeps the run number and so the ID; an explicit
// re-run takes the next number.
func ReleaseRunID(org, application, revision ID, run uint64) ID {
	var number [8]byte
	binary.BigEndian.PutUint64(number[:], run)
	return derivedID("release-command/run", org[:], application[:], revision[:], number[:])
}
