package remux

type Draft struct {
	Title             string          `json:"title"`
	SourcePath        string          `json:"sourcePath,omitempty"`
	MakeMKVSourcePath string          `json:"makemkvSourcePath,omitempty"`
	Playlist          string          `json:"playlistName"`
	OutputPath        string          `json:"outputPath,omitempty"`
	Video             VideoTrack      `json:"video"`
	Audio             []AudioTrack    `json:"audio"`
	Subtitles         []SubtitleTrack `json:"subtitles"`
}

type VideoTrack struct {
	Name       string `json:"name"`
	Resolution string `json:"resolution"`
	Codec      string `json:"codec"`
	HDRType    string `json:"hdrType,omitempty"`
	DVProfile  string `json:"dvProfile,omitempty"`
}

type AudioTrack struct {
	ID          string `json:"id"`
	SourceIndex int    `json:"sourceIndex"`
	Name        string `json:"name"`
	Language    string `json:"language"`
	CodecLabel  string `json:"codecLabel,omitempty"`
	Default     bool   `json:"default"`
	Selected    bool   `json:"selected"`
}

type SubtitleTrack struct {
	ID          string `json:"id"`
	SourceIndex int    `json:"sourceIndex"`
	Name        string `json:"name"`
	Language    string `json:"language"`
	Default     bool   `json:"default"`
	Selected    bool   `json:"selected"`
	Forced      bool   `json:"forced,omitempty"`
}
