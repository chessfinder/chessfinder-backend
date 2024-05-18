package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/aws/aws-sdk-go/service/dynamodb/dynamodbattribute"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/api"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/archives"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/parallel_downloads"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/queue"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/zulu"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/wiremock/go-wiremock"
)

func Test_in_the_faster_download_mode_ArchiveDownloader_should_emit_DownloadGameCommands_for_all_archives_for_a_new_user(t *testing.T) {
	downloader.fasterDownloadParallelUnits = 10
	var err error

	startOfTest := time.Now()
	startOfTest = startOfTest.Add(-time.Second)

	defer wiremockClient.Reset()

	username := uuid.New().String()
	userResource := fmt.Sprintf("%v/pub/player/%v", chessDotComUrl, username)

	usersProfileReponseBody := fmt.Sprintf(
		`{
      "player_id": 191338281,
      "@id": "%v",
      "url": "https://www.chess.com/member/%v",
      "username": "%v",
      "followers": 10,
      "country": "https://api.chess.com/pub/country/AM",
      "last_online": 1678264516,
      "joined": 1658920370,
      "status": "premium",
      "is_streamer": false,
      "verified": false,
      "league": "Champion"
    }`,
		userResource,
		username,
		username,
	)

	getUsersProfileStub := wiremock.Get(wiremock.URLPathEqualTo(fmt.Sprintf("/pub/player/%v", username))).
		WillReturnResponse(
			wiremock.NewResponse().
				WithBody(usersProfileReponseBody).
				WithHeader("Content-Type", "application/json").
				WithStatus(http.StatusOK),
		)
	err = wiremockClient.StubFor(getUsersProfileStub)
	assert.NoError(t, err)

	archivesResponseBody := fmt.Sprintf(
		`{
			"archives": [
				"https://api.chess.com/pub/player/%v/games/2021/10",
				"https://api.chess.com/pub/player/%v/games/2021/11",
				"https://api.chess.com/pub/player/%v/games/2021/12"
			]
		}`, username, username, username,
	)

	getArchivesStub := wiremock.Get(wiremock.URLPathEqualTo(fmt.Sprintf("/pub/player/%v/games/archives", username))).
		WillReturnResponse(
			wiremock.NewResponse().
				WithBody(archivesResponseBody).
				WithHeader("Content-Type", "application/json").
				WithStatus(http.StatusOK),
		)
	err = wiremockClient.StubFor(getArchivesStub)
	assert.NoError(t, err)

	requestId := uuid.New().String()

	event := events.APIGatewayV2HTTPRequest{
		Body: fmt.Sprintf(`{"username":"%v", "platform": "CHESS_DOT_COM"}`, username),
		RequestContext: events.APIGatewayV2HTTPRequestContext{
			HTTP: events.APIGatewayV2HTTPRequestContextHTTPDescription{
				Method: "POST",
				Path:   "/api/faster/game",
			},
			RequestID: requestId,
		},
	}

	actualResponse, err := downloader.DownloadArchiveAndDistributeDownloadGameCommands(&event)
	assert.NoError(t, err)

	startOfCheck := time.Now()
	startOfCheck = startOfCheck.Add(time.Second)

	assert.Equal(t, http.StatusOK, actualResponse.StatusCode, "Response status code is not 200!")

	actualDownloadResponse := DownloadResponse{}
	err = json.Unmarshal([]byte(actualResponse.Body), &actualDownloadResponse)
	assert.NoError(t, err)

	downloadId := actualDownloadResponse.DownloadId

	actualDownloadSummaryRecord, err := fetchDownloadSummaryRecord(downloadId)
	assert.NoError(t, err)
	assert.NotNil(t, actualDownloadSummaryRecord)
	assert.WithinRange(t, time.Time(actualDownloadSummaryRecord.StartAt.ToTime()), startOfTest, startOfCheck)
	assert.Equal(t, 3, actualDownloadSummaryRecord.Total)

	actualFirstDownloadArchiveRecord, err := fetchDownloadArchiveRecord(downloadId, "2021/10")
	assert.NoError(t, err)
	assert.NotNil(t, actualFirstDownloadArchiveRecord)
	assert.Equal(t, parallel_downloads.DownloadPending, actualFirstDownloadArchiveRecord.DownloadStatus)
	assert.Nil(t, actualFirstDownloadArchiveRecord.DownloadedAt)

	actualSecondDownloadArchiveRecord, err := fetchDownloadArchiveRecord(downloadId, "2021/11")
	assert.NoError(t, err)
	assert.NotNil(t, actualSecondDownloadArchiveRecord)
	assert.Equal(t, parallel_downloads.DownloadPending, actualSecondDownloadArchiveRecord.DownloadStatus)
	assert.Nil(t, actualSecondDownloadArchiveRecord.DownloadedAt)

	actualThirdDownloadArchiveRecord, err := fetchDownloadArchiveRecord(downloadId, "2021/12")
	assert.NoError(t, err)
	assert.NotNil(t, actualThirdDownloadArchiveRecord)
	assert.Equal(t, parallel_downloads.DownloadPending, actualThirdDownloadArchiveRecord.DownloadStatus)
	assert.Nil(t, actualThirdDownloadArchiveRecord.DownloadedAt)

	verifyGetUsersProfileStub, err := wiremockClient.Verify(getUsersProfileStub.Request(), 1)
	assert.NoError(t, err)
	assert.Equal(t, true, verifyGetUsersProfileStub, fmt.Sprintf("Stub of getting user profile %v was not called!", username))

	verifyGetArchivesStub, err := wiremockClient.Verify(getArchivesStub.Request(), 1)
	assert.NoError(t, err)
	assert.Equal(t, true, verifyGetArchivesStub, "Stub of getting archives was not called!")

	archiveResource_2021_10 := fmt.Sprintf("https://api.chess.com/pub/player/%v/games/2021/10", username)
	archive_2021_10, err := archivesTable.GetArchiveRecord(userResource, "2021/10")
	assert.NoError(t, err)
	assert.NotNil(t, archive_2021_10)

	expectedArchive_2021_10 := archives.ArchiveRecord{
		UserResource: userResource,
		ArchiveMonth: "2021/10",
		Resource:     archiveResource_2021_10,
		Year:         2021,
		Month:        10,
		DownloadedAt: nil,
		Downloaded:   0,
	}

	assert.Equal(t, expectedArchive_2021_10, *archive_2021_10)

	archiveResource_2021_11 := fmt.Sprintf("https://api.chess.com/pub/player/%v/games/2021/11", username)
	archive_2021_11, err := archivesTable.GetArchiveRecord(userResource, "2021/11")
	assert.NoError(t, err)
	assert.NotNil(t, archive_2021_11)

	expectedArchive_2021_11 := archives.ArchiveRecord{
		UserResource: userResource,
		ArchiveMonth: "2021/11",
		Resource:     archiveResource_2021_11,
		Year:         2021,
		Month:        11,
		DownloadedAt: nil,
		Downloaded:   0,
	}

	assert.Equal(t, expectedArchive_2021_11, *archive_2021_11)

	archiveId_2021_12 := fmt.Sprintf("https://api.chess.com/pub/player/%v/games/2021/12", username)
	archive_2021_12, err := archivesTable.GetArchiveRecord(userResource, "2021/12")
	assert.NoError(t, err)
	assert.NotNil(t, archive_2021_12)

	expectedArchive_2021_12 := archives.ArchiveRecord{
		UserResource: userResource,
		ArchiveMonth: "2021/12",
		Resource:     archiveId_2021_12,
		Year:         2021,
		Month:        12,
		DownloadedAt: nil,
		Downloaded:   0,
	}

	assert.Equal(t, expectedArchive_2021_12, *archive_2021_12, fmt.Sprintf("Archive %v is not present in %v table!", archiveId_2021_12, downloader.archivesTableName))

	lastThreeCommands, err := queue.GetLastNCommands(sqsClient, downloader.downloadGamesQueueUrl, 3)
	assert.NoError(t, err)

	actualCommands := make([]queue.DownloadGamesCommand, len(lastThreeCommands))
	for i, message := range lastThreeCommands {
		var command queue.DownloadGamesCommand
		err = json.Unmarshal([]byte(*message.Body), &command)
		if err != nil {
			return
		}
		actualCommands[i] = command
	}
	assert.NoError(t, err)

	expectedCommand_2021_10 := queue.DownloadGamesCommand{
		UserResource:    userResource,
		ArchiveMonth:    "2021/10",
		ArchiveResource: archiveResource_2021_10,
		DownloadId:      downloadId,
	}
	expectedMessageGroupId_2021_10 := userResource + "#" + "0"
	assert.Equal(t, expectedCommand_2021_10, actualCommands[0], "Commands are not equal!")
	assert.Equal(t, expectedMessageGroupId_2021_10, expectedMessageGroupId_2021_10, "Localstack does not return messageGroupId!")

	expectedCommand_2021_11 := queue.DownloadGamesCommand{
		UserResource:    userResource,
		ArchiveMonth:    "2021/11",
		ArchiveResource: archiveResource_2021_11,
		DownloadId:      downloadId,
	}
	expectedMessageGroupId_2021_11 := userResource + "#" + "1"
	assert.Equal(t, expectedCommand_2021_11, actualCommands[1], "Commands are not equal!")
	assert.Equal(t, expectedMessageGroupId_2021_11, expectedMessageGroupId_2021_11, "Localstack does not return messageGroupId!")

	expectedCommand_2021_12 := queue.DownloadGamesCommand{
		UserResource:    userResource,
		ArchiveMonth:    "2021/12",
		ArchiveResource: archiveId_2021_12,
		DownloadId:      downloadId,
	}
	expectedMessageGroupId_2021_12 := userResource + "#" + "2"
	assert.Equal(t, expectedCommand_2021_12, actualCommands[2], "Commands are not equal!")
	assert.Equal(t, expectedMessageGroupId_2021_12, expectedMessageGroupId_2021_12, "Localstack does not return messageGroupId!")

	lastNCommandsFromNotificationQueue, err := queue.GetLastNCommands(sqsClient, notificationQueueUrl, 1)
	assert.NoError(t, err)

	expectedNotification := fmt.Sprintf(
		`{"requestId":"%s","message":"download games for %s"}`,
		requestId,
		username,
	)
	actualNotification := lastNCommandsFromNotificationQueue[0].Body

	assert.Equal(t, expectedNotification, *actualNotification)

}

func Test_in_the_faster_download_mode_ArchiveDownloader_should_emit_DownloadGameCommands_for_partially_downloaded_archives_as_continuation_for_the_previous_downloading_process(t *testing.T) {
	downloader.fasterDownloadParallelUnits = 10
	var err error

	defer wiremockClient.Reset()

	startOfTest := time.Now()
	startOfTest = startOfTest.Add(-time.Second)

	username := uuid.New().String()
	userResource := fmt.Sprintf("%v/pub/player/%v", chessDotComUrl, username)

	archiveResource_2021_10 := fmt.Sprintf("https://api.chess.com/pub/player/%v/games/2021/10", username)
	existingArchive_2021_10 := archives.ArchiveRecord{
		UserResource: userResource,
		ArchiveMonth: "2021/10",
		Resource:     archiveResource_2021_10,
		Year:         2021,
		Month:        10,
		Downloaded:   0,
		DownloadedAt: nil,
	}

	archiveResource_2021_11 := fmt.Sprintf("https://api.chess.com/pub/player/%v/games/2021/11", username)
	archive_2021_11_downloadedAt := db.Zuludatetime(time.Date(2021, 11, 1, 11, 30, 17, 123000000, time.UTC))
	existingArchive_2021_11 := archives.ArchiveRecord{
		UserResource: userResource,
		ArchiveMonth: "2021/11",
		Resource:     archiveResource_2021_11,
		Year:         2021,
		Month:        11,
		Downloaded:   15,
		DownloadedAt: &archive_2021_11_downloadedAt,
	}

	archiveResource_2021_12 := fmt.Sprintf("https://api.chess.com/pub/player/%v/games/2021/12", username)
	archive_2021_12_downloadedAt := db.Zuludatetime(time.Date(2022, 1, 1, 11, 30, 17, 123000000, time.UTC))
	existingArchive_2021_12 := archives.ArchiveRecord{
		UserResource: userResource,
		ArchiveMonth: "2021/12",
		Resource:     archiveResource_2021_12,
		Year:         2021,
		Month:        12,
		Downloaded:   1111,
		DownloadedAt: &archive_2021_12_downloadedAt,
	}

	allArchives := []archives.ArchiveRecord{
		existingArchive_2021_10,
		existingArchive_2021_11,
		existingArchive_2021_12,
	}
	err = archivesTable.PutArchiveRecords(allArchives)
	assert.NoError(t, err)

	usersProfileReponseBody := fmt.Sprintf(
		`{
      "player_id": 191338281,
      "@id": "%v",
      "url": "https://www.chess.com/member/%v",
      "username": "%v",
      "followers": 10,
      "country": "https://api.chess.com/pub/country/AM",
      "last_online": 1678264516,
      "joined": 1658920370,
      "status": "premium",
      "is_streamer": false,
      "verified": false,
      "league": "Champion"
    }`,
		userResource,
		username,
		username,
	)

	getUsersProfileStub := wiremock.Get(wiremock.URLPathEqualTo(fmt.Sprintf("/pub/player/%v", username))).
		WillReturnResponse(
			wiremock.NewResponse().
				WithBody(usersProfileReponseBody).
				WithHeader("Content-Type", "application/json").
				WithStatus(http.StatusOK),
		)
	err = wiremockClient.StubFor(getUsersProfileStub)
	assert.NoError(t, err)

	archivesResponseBody := fmt.Sprintf(
		`{
			"archives": [
				"https://api.chess.com/pub/player/%v/games/2021/10",
				"https://api.chess.com/pub/player/%v/games/2021/11",
				"https://api.chess.com/pub/player/%v/games/2021/12"
			]
		}`, username, username, username,
	)

	getArchivesStub := wiremock.Get(wiremock.URLPathEqualTo(fmt.Sprintf("/pub/player/%v/games/archives", username))).
		WillReturnResponse(
			wiremock.NewResponse().
				WithBody(archivesResponseBody).
				WithHeader("Content-Type", "application/json").
				WithStatus(http.StatusOK),
		)
	err = wiremockClient.StubFor(getArchivesStub)
	assert.NoError(t, err)

	requestId := uuid.New().String()
	event := events.APIGatewayV2HTTPRequest{
		Body: fmt.Sprintf(`{"username":"%v", "platform": "CHESS_DOT_COM"}`, username),
		RequestContext: events.APIGatewayV2HTTPRequestContext{
			HTTP: events.APIGatewayV2HTTPRequestContextHTTPDescription{
				Method: "POST",
				Path:   "/api/faster/game",
			},
			RequestID: requestId,
		},
	}

	actualResponse, err := downloader.DownloadArchiveAndDistributeDownloadGameCommands(&event)
	startOfCheck := time.Now()
	startOfCheck = startOfCheck.Add(time.Second)

	assert.NoError(t, err)
	assert.Equal(t, http.StatusOK, actualResponse.StatusCode, "Response status code is not 200!")

	actualDownloadResponse := DownloadResponse{}
	err = json.Unmarshal([]byte(actualResponse.Body), &actualDownloadResponse)
	assert.NoError(t, err)

	downloadId := actualDownloadResponse.DownloadId

	actualDownloadRecord, err := fetchDownloadSummaryRecord(downloadId)
	assert.NoError(t, err)
	assert.NotNil(t, actualDownloadRecord)

	actualDownloadSummaryRecord, err := fetchDownloadSummaryRecord(downloadId)
	assert.NoError(t, err)
	assert.NotNil(t, actualDownloadSummaryRecord)
	assert.WithinRange(t, time.Time(actualDownloadSummaryRecord.StartAt.ToTime()), startOfTest, startOfCheck)
	assert.Equal(t, 2, actualDownloadSummaryRecord.Total)

	actualFirstDownloadArchiveRecord, err := fetchDownloadArchiveRecord(downloadId, "2021/10")
	assert.NoError(t, err)
	assert.NotNil(t, actualFirstDownloadArchiveRecord)
	assert.Equal(t, parallel_downloads.DownloadPending, actualFirstDownloadArchiveRecord.DownloadStatus)
	assert.Nil(t, actualFirstDownloadArchiveRecord.DownloadedAt)

	actualSecondDownloadArchiveRecord, err := fetchDownloadArchiveRecord(downloadId, "2021/11")
	assert.NoError(t, err)
	assert.NotNil(t, actualSecondDownloadArchiveRecord)
	assert.Equal(t, parallel_downloads.DownloadPending, actualSecondDownloadArchiveRecord.DownloadStatus)
	assert.Nil(t, actualSecondDownloadArchiveRecord.DownloadedAt)

	actualThirdDownloadArchiveRecord, err := fetchDownloadArchiveRecord(downloadId, "2021/12")
	assert.NoError(t, err)
	assert.Nil(t, actualThirdDownloadArchiveRecord)

	verifyGetUsersProfileStub, err := wiremockClient.Verify(getUsersProfileStub.Request(), 1)
	assert.NoError(t, err)
	assert.Equal(t, true, verifyGetUsersProfileStub, fmt.Sprintf("Stub of getting user profile %v was not called!", username))

	verifyGetArchivesStub, err := wiremockClient.Verify(getArchivesStub.Request(), 1)
	assert.NoError(t, err)

	assert.Equal(t, true, verifyGetArchivesStub, "Stub of getting archives was not called!")

	lastTwoCommands, err := queue.GetLastNCommands(sqsClient, downloader.downloadGamesQueueUrl, 2)
	assert.NoError(t, err)

	actualCommands := make([]queue.DownloadGamesCommand, len(lastTwoCommands))
	for i, message := range lastTwoCommands {
		var command queue.DownloadGamesCommand
		err = json.Unmarshal([]byte(*message.Body), &command)
		if err != nil {
			return
		}
		actualCommands[i] = command
	}
	assert.NoError(t, err)

	expectedCommand_2021_10 := queue.DownloadGamesCommand{
		UserResource:    userResource,
		ArchiveMonth:    "2021/10",
		ArchiveResource: archiveResource_2021_10,
		DownloadId:      downloadId,
	}
	assert.Equal(t, expectedCommand_2021_10, actualCommands[0], "Commands are not equal!")

	expectedCommand_2021_11 := queue.DownloadGamesCommand{
		UserResource:    userResource,
		ArchiveMonth:    "2021/11",
		ArchiveResource: archiveResource_2021_11,
		DownloadId:      downloadId,
	}
	assert.Equal(t, expectedCommand_2021_11, actualCommands[1], "Commands are not equal!")

	lastNCommandsFromNotificationQueue, err := queue.GetLastNCommands(sqsClient, notificationQueueUrl, 1)
	assert.NoError(t, err)

	expectedNotification := fmt.Sprintf(
		`{"requestId":"%s","message":"download games for %s"}`,
		requestId,
		username,
	)
	actualNotification := lastNCommandsFromNotificationQueue[0].Body

	assert.Equal(t, expectedNotification, *actualNotification)

}

func Test_in_the_faster_download_mode_ArchiveDownloader_should_return_id_of_the_previous_download_process_and_never_start_downloading(t *testing.T) {
	downloader.fasterDownloadParallelUnits = 10
	var err error
	startOfTest := time.Now()
	startOfTest = startOfTest.Add(-time.Second)

	err = deleteAllDownloads()
	assert.NoError(t, err)

	defer wiremockClient.Reset()

	username := strings.ToLower(uuid.New().String())
	userResource := fmt.Sprintf("%v/pub/player/%v", chessDotComUrl, username)

	stillValidDownloadSummaryStartedAt := startOfTest.Add(-downloader.downloadInfoExpiresIn + time.Minute)
	stillValidDownloadId, err := parallelDownloadsTable.InitiateDownloadRecord(userResource, stillValidDownloadSummaryStartedAt, []string{"2021/10", "2021/11", "2021/12"})
	assert.NoError(t, err)

	usersProfileReponseBody := fmt.Sprintf(
		`{
      "player_id": 191338281,
      "@id": "%v",
      "url": "https://www.chess.com/member/%v",
      "username": "%v",
      "followers": 10,
      "country": "https://api.chess.com/pub/country/AM",
      "last_online": 1678264516,
      "joined": 1658920370,
      "status": "premium",
      "is_streamer": false,
      "verified": false,
      "league": "Champion"
    }`,
		userResource,
		username,
		username,
	)

	getUsersProfileStub := wiremock.Get(wiremock.URLPathEqualTo(fmt.Sprintf("/pub/player/%v", username))).
		WillReturnResponse(
			wiremock.NewResponse().
				WithBody(usersProfileReponseBody).
				WithHeader("Content-Type", "application/json").
				WithStatus(http.StatusOK),
		)
	err = wiremockClient.StubFor(getUsersProfileStub)
	assert.NoError(t, err)

	archivesResponseBody := fmt.Sprintf(
		`{
			"archives": [
				"https://api.chess.com/pub/player/%v/games/2021/10",
				"https://api.chess.com/pub/player/%v/games/2021/11",
				"https://api.chess.com/pub/player/%v/games/2021/12"
			]
		}`, username, username, username,
	)

	getArchivesStub := wiremock.Get(wiremock.URLPathEqualTo(fmt.Sprintf("/pub/player/%v/games/archives", username))).
		WillReturnResponse(
			wiremock.NewResponse().
				WithBody(archivesResponseBody).
				WithHeader("Content-Type", "application/json").
				WithStatus(http.StatusOK),
		)
	err = wiremockClient.StubFor(getArchivesStub)
	assert.NoError(t, err)

	requestId := uuid.New().String()

	event := events.APIGatewayV2HTTPRequest{
		Body: fmt.Sprintf(`{"username":"%v", "platform": "CHESS_DOT_COM"}`, username),
		RequestContext: events.APIGatewayV2HTTPRequestContext{
			HTTP: events.APIGatewayV2HTTPRequestContextHTTPDescription{
				Method: "POST",
				Path:   "/api/faster/game",
			},
			RequestID: requestId,
		},
	}

	actualResponse, err := downloader.DownloadArchiveAndDistributeDownloadGameCommands(&event)
	assert.NoError(t, err)

	assert.Equal(t, http.StatusOK, actualResponse.StatusCode, "Response status code is not 200!")

	actualDownloadResponse := DownloadResponse{}
	err = json.Unmarshal([]byte(actualResponse.Body), &actualDownloadResponse)
	assert.NoError(t, err)

	actualDownloadId := actualDownloadResponse.DownloadId
	assert.Equal(t, stillValidDownloadId, actualDownloadId)

	actualDownloadSummaryRecord, err := fetchDownloadSummaryRecord(actualDownloadId)
	assert.NoError(t, err)
	assert.NotNil(t, actualDownloadSummaryRecord)

	assert.Equal(t, zulu.DateTimeFromTime(stillValidDownloadSummaryStartedAt), actualDownloadSummaryRecord.StartAt)

	verifyGetUsersProfileStub, err := wiremockClient.Verify(getUsersProfileStub.Request(), 1)
	assert.NoError(t, err)
	assert.Equal(t, true, verifyGetUsersProfileStub, fmt.Sprintf("Stub of getting user profile %v was not called!", username))

	verifyGetArchivesStub, err := wiremockClient.Verify(getArchivesStub.Request(), 0)
	assert.NoError(t, err)
	assert.Equal(t, true, verifyGetArchivesStub, "Stub of getting archives was not called!")

	lastNCommandsFromNotificationQueue, err := queue.GetLastNCommands(sqsClient, notificationQueueUrl, 1)
	assert.NoError(t, err)

	expectedNotification := fmt.Sprintf(
		`{"requestId":"%s","message":"download games for %s"}`,
		requestId,
		username,
	)
	actualNotification := lastNCommandsFromNotificationQueue[0].Body

	assert.Equal(t, expectedNotification, *actualNotification)

}

func Test_in_the_faster_download_mode_when_the_latest_download_process_is_old_ArchiveDownloader_should_ignore_it_and_start_a_new_one(t *testing.T) {
	downloader.fasterDownloadParallelUnits = 10
	var err error

	startOfTest := time.Now()
	startOfTest = startOfTest.Add(-time.Second)

	defer wiremockClient.Reset()

	username := uuid.New().String()
	userResource := fmt.Sprintf("%v/pub/player/%v", chessDotComUrl, username)

	veryOldDownloadSummaryStartedAt := startOfTest.Add(-downloader.downloadInfoExpiresIn - time.Minute)
	veryOldDownloadId, err := parallelDownloadsTable.InitiateDownloadRecord(userResource, veryOldDownloadSummaryStartedAt, []string{"2021/10", "2021/11", "2021/12"})
	assert.NoError(t, err)

	usersProfileReponseBody := fmt.Sprintf(
		`{
      "player_id": 191338281,
      "@id": "%v",
      "url": "https://www.chess.com/member/%v",
      "username": "%v",
      "followers": 10,
      "country": "https://api.chess.com/pub/country/AM",
      "last_online": 1678264516,
      "joined": 1658920370,
      "status": "premium",
      "is_streamer": false,
      "verified": false,
      "league": "Champion"
    }`,
		userResource,
		username,
		username,
	)

	getUsersProfileStub := wiremock.Get(wiremock.URLPathEqualTo(fmt.Sprintf("/pub/player/%v", username))).
		WillReturnResponse(
			wiremock.NewResponse().
				WithBody(usersProfileReponseBody).
				WithHeader("Content-Type", "application/json").
				WithStatus(http.StatusOK),
		)
	err = wiremockClient.StubFor(getUsersProfileStub)
	assert.NoError(t, err)

	archivesResponseBody := fmt.Sprintf(
		`{
			"archives": [
				"https://api.chess.com/pub/player/%v/games/2021/10",
				"https://api.chess.com/pub/player/%v/games/2021/11",
				"https://api.chess.com/pub/player/%v/games/2021/12"
			]
		}`, username, username, username,
	)

	getArchivesStub := wiremock.Get(wiremock.URLPathEqualTo(fmt.Sprintf("/pub/player/%v/games/archives", username))).
		WillReturnResponse(
			wiremock.NewResponse().
				WithBody(archivesResponseBody).
				WithHeader("Content-Type", "application/json").
				WithStatus(http.StatusOK),
		)
	err = wiremockClient.StubFor(getArchivesStub)
	assert.NoError(t, err)

	requestId := uuid.New().String()

	event := events.APIGatewayV2HTTPRequest{
		Body: fmt.Sprintf(`{"username":"%v", "platform": "CHESS_DOT_COM"}`, username),
		RequestContext: events.APIGatewayV2HTTPRequestContext{
			HTTP: events.APIGatewayV2HTTPRequestContextHTTPDescription{
				Method: "POST",
				Path:   "/api/faster/game",
			},
			RequestID: requestId,
		},
	}

	actualResponse, err := downloader.DownloadArchiveAndDistributeDownloadGameCommands(&event)
	assert.NoError(t, err)

	startOfCheck := time.Now()
	startOfCheck = startOfCheck.Add(time.Second)

	assert.Equal(t, http.StatusOK, actualResponse.StatusCode, "Response status code is not 200!")

	actualDownloadResponse := DownloadResponse{}
	err = json.Unmarshal([]byte(actualResponse.Body), &actualDownloadResponse)
	assert.NoError(t, err)

	actualDownloadId := actualDownloadResponse.DownloadId
	assert.NotEqual(t, veryOldDownloadId, actualDownloadId)

	actualDownloadSummaryRecord, err := fetchDownloadSummaryRecord(actualDownloadId)
	assert.NoError(t, err)
	assert.NotNil(t, actualDownloadSummaryRecord)
	assert.WithinRange(t, time.Time(actualDownloadSummaryRecord.StartAt.ToTime()), startOfTest, startOfCheck)
	assert.Equal(t, 3, actualDownloadSummaryRecord.Total)

	actualFirstDownloadArchiveRecord, err := fetchDownloadArchiveRecord(actualDownloadId, "2021/10")
	assert.NoError(t, err)
	assert.NotNil(t, actualFirstDownloadArchiveRecord)
	assert.Equal(t, parallel_downloads.DownloadPending, actualFirstDownloadArchiveRecord.DownloadStatus)
	assert.Nil(t, actualFirstDownloadArchiveRecord.DownloadedAt)

	actualSecondDownloadArchiveRecord, err := fetchDownloadArchiveRecord(actualDownloadId, "2021/11")
	assert.NoError(t, err)
	assert.NotNil(t, actualSecondDownloadArchiveRecord)
	assert.Equal(t, parallel_downloads.DownloadPending, actualSecondDownloadArchiveRecord.DownloadStatus)
	assert.Nil(t, actualSecondDownloadArchiveRecord.DownloadedAt)

	actualThirdDownloadArchiveRecord, err := fetchDownloadArchiveRecord(actualDownloadId, "2021/12")
	assert.NoError(t, err)
	assert.NotNil(t, actualThirdDownloadArchiveRecord)
	assert.Equal(t, parallel_downloads.DownloadPending, actualThirdDownloadArchiveRecord.DownloadStatus)
	assert.Nil(t, actualThirdDownloadArchiveRecord.DownloadedAt)

	verifyGetUsersProfileStub, err := wiremockClient.Verify(getUsersProfileStub.Request(), 1)
	assert.NoError(t, err)
	assert.Equal(t, true, verifyGetUsersProfileStub, fmt.Sprintf("Stub of getting user profile %v was not called!", username))

	verifyGetArchivesStub, err := wiremockClient.Verify(getArchivesStub.Request(), 1)
	assert.NoError(t, err)
	assert.Equal(t, true, verifyGetArchivesStub, "Stub of getting archives was not called!")

	archiveResource_2021_10 := fmt.Sprintf("https://api.chess.com/pub/player/%v/games/2021/10", username)
	archive_2021_10, err := archivesTable.GetArchiveRecord(userResource, "2021/10")
	assert.NoError(t, err)
	assert.NotNil(t, archive_2021_10)

	expectedArchive_2021_10 := archives.ArchiveRecord{
		UserResource: userResource,
		ArchiveMonth: "2021/10",
		Resource:     archiveResource_2021_10,
		Year:         2021,
		Month:        10,
		DownloadedAt: nil,
		Downloaded:   0,
	}

	assert.Equal(t, expectedArchive_2021_10, *archive_2021_10)

	archiveResource_2021_11 := fmt.Sprintf("https://api.chess.com/pub/player/%v/games/2021/11", username)
	archive_2021_11, err := archivesTable.GetArchiveRecord(userResource, "2021/11")
	assert.NoError(t, err)
	assert.NotNil(t, archive_2021_11)

	expectedArchive_2021_11 := archives.ArchiveRecord{
		UserResource: userResource,
		ArchiveMonth: "2021/11",
		Resource:     archiveResource_2021_11,
		Year:         2021,
		Month:        11,
		DownloadedAt: nil,
		Downloaded:   0,
	}

	assert.Equal(t, expectedArchive_2021_11, *archive_2021_11)

	archiveId_2021_12 := fmt.Sprintf("https://api.chess.com/pub/player/%v/games/2021/12", username)
	archive_2021_12, err := archivesTable.GetArchiveRecord(userResource, "2021/12")
	assert.NoError(t, err)
	assert.NotNil(t, archive_2021_12)

	expectedArchive_2021_12 := archives.ArchiveRecord{
		UserResource: userResource,
		ArchiveMonth: "2021/12",
		Resource:     archiveId_2021_12,
		Year:         2021,
		Month:        12,
		DownloadedAt: nil,
		Downloaded:   0,
	}

	assert.Equal(t, expectedArchive_2021_12, *archive_2021_12, fmt.Sprintf("Archive %v is not present in %v table!", archiveId_2021_12, downloader.archivesTableName))

	lastThreeCommands, err := queue.GetLastNCommands(sqsClient, downloader.downloadGamesQueueUrl, 3)
	assert.NoError(t, err)

	actualCommands := make([]queue.DownloadGamesCommand, len(lastThreeCommands))
	for i, message := range lastThreeCommands {
		var command queue.DownloadGamesCommand
		err = json.Unmarshal([]byte(*message.Body), &command)
		if err != nil {
			return
		}
		actualCommands[i] = command
	}
	assert.NoError(t, err)

	expectedCommand_2021_10 := queue.DownloadGamesCommand{
		UserResource:    userResource,
		ArchiveMonth:    "2021/10",
		ArchiveResource: archiveResource_2021_10,
		DownloadId:      actualDownloadId,
	}
	expectedMessageGroupId_2021_10 := userResource + "#" + "0"
	assert.Equal(t, expectedCommand_2021_10, actualCommands[0], "Commands are not equal!")
	assert.Equal(t, expectedMessageGroupId_2021_10, expectedMessageGroupId_2021_10, "Localstack does not return messageGroupId!")

	expectedCommand_2021_11 := queue.DownloadGamesCommand{
		UserResource:    userResource,
		ArchiveMonth:    "2021/11",
		ArchiveResource: archiveResource_2021_11,
		DownloadId:      actualDownloadId,
	}
	expectedMessageGroupId_2021_11 := userResource + "#" + "1"
	assert.Equal(t, expectedCommand_2021_11, actualCommands[1], "Commands are not equal!")
	assert.Equal(t, expectedMessageGroupId_2021_11, expectedMessageGroupId_2021_11, "Localstack does not return messageGroupId!")

	expectedCommand_2021_12 := queue.DownloadGamesCommand{
		UserResource:    userResource,
		ArchiveMonth:    "2021/12",
		ArchiveResource: archiveId_2021_12,
		DownloadId:      actualDownloadId,
	}
	expectedMessageGroupId_2021_12 := userResource + "#" + "2"
	assert.Equal(t, expectedCommand_2021_12, actualCommands[2], "Commands are not equal!")
	assert.Equal(t, expectedMessageGroupId_2021_12, expectedMessageGroupId_2021_12, "Localstack does not return messageGroupId!")

	lastNCommandsFromNotificationQueue, err := queue.GetLastNCommands(sqsClient, notificationQueueUrl, 1)
	assert.NoError(t, err)

	expectedNotification := fmt.Sprintf(
		`{"requestId":"%s","message":"download games for %s"}`,
		requestId,
		username,
	)
	actualNotification := lastNCommandsFromNotificationQueue[0].Body

	assert.Equal(t, expectedNotification, *actualNotification)

}

func Test_in_the_faster_download_mode_ArchiveDownloader_should_return_error_if_the_username_if_empty(t *testing.T) {
	downloader.fasterDownloadParallelUnits = 10
	var err error

	err = deleteAllDownloads()
	assert.NoError(t, err)

	defer wiremockClient.Reset()

	username := ""

	requestId := uuid.New().String()

	event := events.APIGatewayV2HTTPRequest{
		Body: fmt.Sprintf(`{"username":"%v", "platform": "CHESS_DOT_COM"}`, username),
		RequestContext: events.APIGatewayV2HTTPRequestContext{
			HTTP: events.APIGatewayV2HTTPRequestContextHTTPDescription{
				Method: "POST",
				Path:   "/api/faster/game",
			},
			RequestID: requestId,
		},
	}

	actualResponse, err := api.WithRecover(downloader.DownloadArchiveAndDistributeDownloadGameCommands)(&event)
	assert.NoError(t, err)
	expectedResponseBody := `{"code": "INVALID_USERNAME", "message":"Username cannot be empty!"}`

	assert.Equal(t, http.StatusUnprocessableEntity, actualResponse.StatusCode, "Response status code is not 422!")
	assert.JSONEq(t, expectedResponseBody, actualResponse.Body, "Response body is not as expected!")

	time.Sleep(1 * time.Second)

	expectedNotification := fmt.Sprintf(
		`{"requestId":"%s","message":"download games for %s"}`,
		requestId,
		username,
	)

	lastNCommandsFromNotificationQueue, err := queue.GetLastNCommands(sqsClient, notificationQueueUrl, 1)
	assert.NoError(t, err)

	assert.Len(t, lastNCommandsFromNotificationQueue, 1)
	actualNotification := lastNCommandsFromNotificationQueue[0].Body

	assert.Equal(t, expectedNotification, *actualNotification)

}

func Test_in_the_faster_download_mode_ArchiveDownloader_should_return_error_if_user_is_not_found_in_chess_com(t *testing.T) {
	downloader.fasterDownloadParallelUnits = 10
	var err error

	err = deleteAllDownloads()
	assert.NoError(t, err)

	defer wiremockClient.Reset()

	username := uuid.New().String()

	usersProfileReponseBody := `{
		"message": "Profile not found or something like that!"
	}`

	getUsersProfileStub := wiremock.Get(wiremock.URLPathEqualTo(fmt.Sprintf("/pub/player/%v", username))).
		WillReturnResponse(
			wiremock.NewResponse().
				WithBody(usersProfileReponseBody).
				WithHeader("Content-Type", "application/json").
				WithStatus(http.StatusNotFound),
		)
	err = wiremockClient.StubFor(getUsersProfileStub)
	assert.NoError(t, err)

	archivesResponseBody := fmt.Sprintf(
		`{
			"archives": [
				"https://api.chess.com/pub/player/%v/games/2021/10",
				"https://api.chess.com/pub/player/%v/games/2021/11",
				"https://api.chess.com/pub/player/%v/games/2021/12"
			]
		}`, username, username, username,
	)

	getArchivesStub := wiremock.Get(wiremock.URLPathEqualTo(fmt.Sprintf("/pub/player/%v/games/archives", username))).
		WillReturnResponse(
			wiremock.NewResponse().
				WithBody(archivesResponseBody).
				WithHeader("Content-Type", "application/json").
				WithStatus(http.StatusOK),
		)
	err = wiremockClient.StubFor(getArchivesStub)
	assert.NoError(t, err)

	requestId := uuid.New().String()
	event := events.APIGatewayV2HTTPRequest{
		Body: fmt.Sprintf(`{"username":"%v", "platform": "CHESS_DOT_COM"}`, username),
		RequestContext: events.APIGatewayV2HTTPRequestContext{
			HTTP: events.APIGatewayV2HTTPRequestContextHTTPDescription{
				Method: "POST",
				Path:   "/api/faster/game",
			},
			RequestID: requestId,
		},
	}

	actualResponse, err := api.WithRecover(downloader.DownloadArchiveAndDistributeDownloadGameCommands)(&event)
	assert.NoError(t, err)

	expectedDownloadResponse := fmt.Sprintf(
		`{"code": "PROFILE_NOT_FOUND", "message": "Profile %v is not found!"}`,
		username,
	)

	assert.Equal(t, http.StatusUnprocessableEntity, actualResponse.StatusCode, "Response status code is not 404!")
	assert.JSONEq(t, expectedDownloadResponse, actualResponse.Body, "Response body is not as expected!")

	verifyGetUsersProfileStub, err := wiremockClient.Verify(getUsersProfileStub.Request(), 1)
	assert.NoError(t, err)
	assert.Equal(t, true, verifyGetUsersProfileStub, fmt.Sprintf("Stub of getting user profile %v was not called!", username))

	verifyGetArchivesStub, err := wiremockClient.Verify(getArchivesStub.Request(), 0)
	assert.NoError(t, err)
	assert.Equal(t, true, verifyGetArchivesStub, "Stub of getting archives was not called!")

	lastNCommandsFromNotificationQueue, err := queue.GetLastNCommands(sqsClient, notificationQueueUrl, 1)
	assert.NoError(t, err)

	expectedNotification := fmt.Sprintf(
		`{"requestId":"%s","message":"download games for %s"}`,
		requestId,
		username,
	)
	actualNotification := lastNCommandsFromNotificationQueue[0].Body

	assert.Equal(t, expectedNotification, *actualNotification)

}

func Test_in_the_faster_download_mode_ArchiveDownloader_should_return_error_if_user_is_permanently_deleted_chess_com(t *testing.T) {
	downloader.fasterDownloadParallelUnits = 10
	var err error

	err = deleteAllDownloads()
	assert.NoError(t, err)

	defer wiremockClient.Reset()

	username := uuid.New().String()

	usersProfileReponseBody := `{
		"message": "Profile not found or something like that!"
	}`

	getUsersProfileStub := wiremock.Get(wiremock.URLPathEqualTo(fmt.Sprintf("/pub/player/%v", username))).
		WillReturnResponse(
			wiremock.NewResponse().
				WithBody(usersProfileReponseBody).
				WithHeader("Content-Type", "application/json").
				WithStatus(http.StatusGone),
		)
	err = wiremockClient.StubFor(getUsersProfileStub)
	assert.NoError(t, err)

	archivesResponseBody := fmt.Sprintf(
		`{
			"archives": [
				"https://api.chess.com/pub/player/%v/games/2021/10",
				"https://api.chess.com/pub/player/%v/games/2021/11",
				"https://api.chess.com/pub/player/%v/games/2021/12"
			]
		}`, username, username, username,
	)

	getArchivesStub := wiremock.Get(wiremock.URLPathEqualTo(fmt.Sprintf("/pub/player/%v/games/archives", username))).
		WillReturnResponse(
			wiremock.NewResponse().
				WithBody(archivesResponseBody).
				WithHeader("Content-Type", "application/json").
				WithStatus(http.StatusOK),
		)
	err = wiremockClient.StubFor(getArchivesStub)
	assert.NoError(t, err)

	requestId := uuid.New().String()
	event := events.APIGatewayV2HTTPRequest{
		Body: fmt.Sprintf(`{"username":"%v", "platform": "CHESS_DOT_COM"}`, username),
		RequestContext: events.APIGatewayV2HTTPRequestContext{
			HTTP: events.APIGatewayV2HTTPRequestContextHTTPDescription{
				Method: "POST",
				Path:   "/api/faster/game",
			},
			RequestID: requestId,
		},
	}

	actualResponse, err := api.WithRecover(downloader.DownloadArchiveAndDistributeDownloadGameCommands)(&event)
	assert.NoError(t, err)

	expectedDownloadResponse := fmt.Sprintf(
		`{"code": "PROFILE_NOT_FOUND", "message": "Profile %v is not found!"}`,
		username,
	)

	assert.Equal(t, http.StatusUnprocessableEntity, actualResponse.StatusCode, "Response status code is not 404!")
	assert.JSONEq(t, expectedDownloadResponse, actualResponse.Body, "Response body is not as expected!")

	verifyGetUsersProfileStub, err := wiremockClient.Verify(getUsersProfileStub.Request(), 1)
	assert.NoError(t, err)
	assert.Equal(t, true, verifyGetUsersProfileStub, fmt.Sprintf("Stub of getting user profile %v was not called!", username))

	verifyGetArchivesStub, err := wiremockClient.Verify(getArchivesStub.Request(), 0)
	assert.NoError(t, err)
	assert.Equal(t, true, verifyGetArchivesStub, "Stub of getting archives was not called!")

	lastNCommandsFromNotificationQueue, err := queue.GetLastNCommands(sqsClient, notificationQueueUrl, 1)
	assert.NoError(t, err)

	expectedNotification := fmt.Sprintf(
		`{"requestId":"%s","message":"download games for %s"}`,
		requestId,
		username,
	)
	actualNotification := lastNCommandsFromNotificationQueue[0].Body

	assert.Equal(t, expectedNotification, *actualNotification)

}

func fetchDownloadSummaryRecord(downloadId string) (downloadRecord *parallel_downloads.DownloadSummaryRecord, err error) {
	items, err := dynamodbClient.GetItem(&dynamodb.GetItemInput{
		TableName: aws.String(parallelDownloadsTable.Name),
		Key: map[string]*dynamodb.AttributeValue{
			"download_id": {
				S: aws.String(downloadId),
			},
			"key": {
				S: aws.String(parallel_downloads.DownloadSummarySortKey),
			},
		},
	})

	if err != nil {
		return
	}

	if len(items.Item) == 0 {
		return
	}

	downloadRecordCadidate := parallel_downloads.DownloadSummaryRecord{}
	err = dynamodbattribute.UnmarshalMap(items.Item, &downloadRecordCadidate)
	if err != nil {
		return
	}

	downloadRecord = &downloadRecordCadidate
	return
}

func fetchDownloadArchiveRecord(downloadId string, archiveMonth string) (downloadRecord *parallel_downloads.DownloadArchiveRecord, err error) {
	items, err := dynamodbClient.GetItem(&dynamodb.GetItemInput{
		TableName: aws.String(parallelDownloadsTable.Name),
		Key: map[string]*dynamodb.AttributeValue{
			"download_id": {
				S: aws.String(downloadId),
			},
			"key": {
				S: aws.String(parallel_downloads.DownloadArchiveSortKeyPrefix + "#" + archiveMonth),
			},
		},
	})

	if err != nil {
		return
	}

	if len(items.Item) == 0 {
		return
	}

	downloadRecordCadidate := parallel_downloads.DownloadArchiveRecord{}
	err = dynamodbattribute.UnmarshalMap(items.Item, &downloadRecordCadidate)
	if err != nil {
		return
	}

	downloadRecord = &downloadRecordCadidate
	return
}
