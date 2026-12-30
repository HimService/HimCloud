package domain

import "context"

type Protection struct {
	Pool                                                string
	DrillDays, Priority, StartHour, EndHour, WindowMbps int
	LastDrill, LastCopy                                 int64
	Source, Target, Kind, Mode                          string
	Degrade                                             bool
	SnapshotBytes                                       int64
	Retention, Interval                                 int
	Encrypted                                           bool
	Mbps                                                int
	State, Detail                                       string
	Finished, Bytes, Required                           int64
}
type ProtectedFile struct {
	Owner                                      string
	Shared                                     bool
	Drive, ID, Parent, Name, Object, SHA, Mime string
	Size                                       int64
	Folder, Trashed                            bool
}
type ProtectionSnapshot struct {
	ID      string
	Created int64
}
type PersonalVersion struct {
	Snapshot, File, Name string
	Created, Size        int64
}
type ProtectionEvent struct {
	Source, Target, Action, State, Detail string
	Started, Finished, Bytes              int64
}
type ProtectionStore interface {
	StandbyInventory(context.Context, string) ([]ProtectedFile, error)
	PromoteStandby(context.Context, Protection, []ProtectedFile) error
	ProtectionEvents(context.Context) ([]ProtectionEvent, error)
	ProtectionChanged(context.Context, string) error
	PersonalVersions(context.Context, string) ([]PersonalVersion, error)
	ProtectionPairForSnapshot(context.Context, string) (string, string, error)
	ProtectionSnapshots(context.Context, Protection) ([]ProtectionSnapshot, error)
	ProtectionRead(context.Context, Protection, string) ([]ProtectedFile, error)
	ProtectionExpired(context.Context, Protection, []ProtectedFile) ([]string, error)
	ProtectionRelease(context.Context, Protection, string) error
	ProtectionReserve(context.Context, Protection, ProtectedFile) error
	ProtectionList(context.Context) ([]Protection, error)
	ProtectionUpdate(context.Context, Protection) error
	ProtectionBind(context.Context, Protection) error
	ProtectionRemove(context.Context, string, string) error
	ProtectionStart(context.Context, Protection) error
	ProtectionFiles(context.Context, string) ([]ProtectedFile, error)
	ProtectionFinish(context.Context, Protection, []ProtectedFile, string, int64) error
	ProtectionHistory(context.Context, Protection) ([]ProtectedFile, error)
}
