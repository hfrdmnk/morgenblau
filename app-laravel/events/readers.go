package events

type ReaderSignedIn struct {
	UserID int64
}

type ReaderEntered struct {
	UserID int64
}
