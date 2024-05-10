package queue

type DownloadGamesCommand struct {
	UserResource    string `json:"userResource"`
	ArchiveMonth    string `json:"archiveMonth"`
	ArchiveResource string `json:"archiveResource"`
	DownloadId      string `json:"downloadId"`
}
