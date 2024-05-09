package archives

import (
	"strconv"
	"strings"

	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db"
)

type ArchiveRecord struct {
	UserResource string           `dynamodbav:"user_resource"`
	ArchiveMonth string           `dynamodbav:"archive_month"`
	Resource     string           `dynamodbav:"resource"`
	Year         int              `dynamodbav:"year"`
	Month        int              `dynamodbav:"month"`
	Downloaded   int              `dynamodbav:"downloaded"`
	DownloadedAt *db.ZuluDateTime `dynamodbav:"downloaded_at"`
}

func FromResource(userResource string, resource string) (archive ArchiveRecord, err error) {
	archiveYearMonth := strings.Split(resource, "/games/")[1]
	archiveSegments := strings.Split(archiveYearMonth, "/")
	maybeYear := archiveSegments[0]
	maybeMonth := archiveSegments[1]

	var year int
	year, err = strconv.Atoi(maybeYear)
	if err != nil {
		return
	}

	var month int
	month, err = strconv.Atoi(maybeMonth)
	if err != nil {
		return
	}

	archive = ArchiveRecord{
		UserResource: userResource,
		ArchiveMonth: archiveYearMonth,
		Resource:     resource,
		Year:         year,
		Month:        month,
		Downloaded:   0,
		DownloadedAt: nil,
	}
	return
}
