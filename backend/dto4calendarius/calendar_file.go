package dto4calendarius

// CalendarFileRequest selects the saved happening, never client-supplied event data.
// An occurrence uses the slot's original date even after it has moved.
type CalendarFileRequest struct {
	HappeningRequest
	SlotID       string `json:"slotID,omitempty"`
	OriginalDate string `json:"originalDate,omitempty"`
}

type CalendarFile struct {
	Content string `json:"content,omitempty"`
	Problem string `json:"problem,omitempty"`
}
