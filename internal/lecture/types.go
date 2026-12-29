// Package lecture defines lecture records and processes transcripts, edits and subtitles.
package lecture

import "regexp"

var uuidPattern = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func ValidID(id string) bool { return uuidPattern.MatchString(id) }

type EditingState struct {
	Correction       bool
	Running          bool
	Rerunning        bool
	Done             bool
	Completed        int
	Total            int
	RerunAvailable   bool
	RestoreAvailable bool
	Error            string
}

type TranscriptView struct {
	TextOnly bool
	Shown    Transcript
	Changes  []Change
	Sources  []int
	Marks    []int
	Editing  EditingState
}

type Job struct {
	ID             string        `json:"id"`
	Name           string        `json:"name"`
	Course         string        `json:"course"`
	Terms          []string      `json:"terms"`
	Provider       string        `json:"provider"`
	ASRModel       string        `json:"asrModel,omitempty"`
	Whisper        bool          `json:"whisper,omitempty"`
	TOSHost        string        `json:"tosHost,omitempty"`
	OldConsole     bool          `json:"oldConsole,omitempty"`
	Part           int           `json:"part,omitempty"`
	Parts          int           `json:"parts,omitempty"`
	CompletedParts int           `json:"completedParts,omitempty"`
	Size           int64         `json:"size"`
	State          string        `json:"state"`
	Duration       float64       `json:"duration,omitempty"`
	Subtitles      bool          `json:"subtitles"`
	SubtitleIssue  string        `json:"subtitleIssue,omitempty"`
	MissingText    bool          `json:"missingText,omitempty"`
	Retryable      bool          `json:"retryable"`
	CanQuery       bool          `json:"canQuery"`
	Message        string        `json:"message,omitempty"`
	CloudID        string        `json:"cloudId,omitempty"`
	QueryNonce     string        `json:"queryNonce,omitempty"`
	APIBase        string        `json:"apiBase,omitempty"`
	SourcePath     string        `json:"sourcePath,omitempty"`
	SourceDigest   string        `json:"sourceDigest,omitempty"`
	AllowSource    string        `json:"allowSource,omitempty"`
	SubmittedAt    int64         `json:"submittedAt,omitempty"`
	NextQuery      int64         `json:"nextQuery,omitempty"`
	Editing        *EditingState `json:"editing,omitempty"`
}

type Segment struct {
	Start *int64 `json:"start_time"`
	End   *int64 `json:"end_time"`
	Text  string `json:"text"`
}

type Transcript struct {
	Text      string         `json:"text"`
	Segments  []Segment      `json:"segments"`
	Originals map[int]string `json:"-"` // Changed lines keyed by visible index, never persisted.
}

type Edit struct {
	ID        *int   `json:"id"`
	From      string `json:"from"`
	To        string `json:"to,omitempty"`
	Evidence  string `json:"evidence,omitempty"`
	Filler    bool   `json:"filler,omitempty"`
	Uncertain bool   `json:"uncertain,omitempty"`
}

type Cache struct {
	Enabled      bool           `json:"enabled"`
	Done         bool           `json:"done"`
	Error        string         `json:"error"`
	Total        int            `json:"totalBatches"`
	Next         int            `json:"nextBatch"`
	Replacements map[int]string `json:"replacements,omitempty"`
	Proposals    []Edit         `json:"proposals,omitempty"`
	Previous     *Cache         `json:"previous,omitempty"`
}

func (j Job) Readable() bool { return j.State == "done" && !j.MissingText }
