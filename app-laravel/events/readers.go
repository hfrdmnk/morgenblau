package events

type ReaderSignedIn struct {
	UserID int64
}

type ReaderEntered struct {
	UserID int64
}

type SyncTrigger string

const (
	SyncLogin  SyncTrigger = "login"
	SyncManual SyncTrigger = "manual"
	SyncRepair SyncTrigger = "repair"
)

type ReaderNeedsSync struct {
	UserID  int64
	Trigger SyncTrigger
}
