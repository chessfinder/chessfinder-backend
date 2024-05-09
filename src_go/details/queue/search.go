package queue

type SearchBoardCommand struct {
	SearchId     string `json:"searchId"`
	Board        string `json:"board"`
	UserResource string `json:"userResource"`
}
