package queue

type DownloadGamesCommand struct {
	UserResource string `json:"userResource"`
	ArchiveMonth string `json:"archiveMonth"`
	DownloadId   string `json:"downloadId"`
}
