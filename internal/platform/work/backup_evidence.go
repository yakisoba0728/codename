package work

type BackupDatabaseEvidence struct {
	Catalog           Digest
	Rows              Digest
	CheckpointSigning *BackupCheckpointKey `json:"-"`
}

type BackupCheckpointKey struct {
	Installation ID
	Generation   Generation
	Public       []byte
}

// VolumeEvidence binds a named-volume archive to its claim and to the content,
// numeric ownership, permission bits and extended attributes of every entry.
type VolumeEvidence struct {
	Claim   ID
	Entries int64
	Content Digest
}

func (e VolumeEvidence) Valid() bool {
	return e.Claim != (ID{}) && e.Entries > 0 && e.Content != (Digest{})
}
