package common

// Event represents a discrete event encoded in EEGDB event chunks.
type Event struct {
	Onset       int64
	Duration    int64
	ChannelID   uint16
	Code        string
	Description string
}
