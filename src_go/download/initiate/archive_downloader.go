package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/cloudwatch"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/aws/aws-sdk-go/service/sqs"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/api"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/archives"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/downloads"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/logging"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/metrics"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/notification"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/queue"
	"go.uber.org/zap"
)

type ArchiveDownloader struct {
	chessDotComUrl        string
	awsConfig             *aws.Config
	archivesTableName     string
	downloadsTableName    string
	downloadGamesQueueUrl string
	metricsNamespace      string
	notificationTopicArn  string
	downloadInfoExpiresIn time.Duration
}

func (downloader *ArchiveDownloader) DownloadArchiveAndDistributeDownloadGameCommands(
	event *events.APIGatewayV2HTTPRequest,
) (responseEvent events.APIGatewayV2HTTPResponse, err error) {
	logger := logging.MustCreateZuluTimeLogger()
	requestId := event.RequestContext.RequestID
	logger = logger.With(zap.String("requestId", requestId))
	defer logger.Sync()

	awsSession, err := session.NewSession(downloader.awsConfig)
	if err != nil {
		logger.Panic("impossible to create an AWS session!")
		return
	}
	postman := notification.NewPostman(awsSession, downloader.notificationTopicArn)

	dynamodbClient := dynamodb.New(awsSession)
	sqsClient := sqs.New(awsSession)
	cloudWatchClient := cloudwatch.New(awsSession)
	chessDotComClient := &http.Client{}

	method := event.RequestContext.HTTP.Method
	path := event.RequestContext.HTTP.Path

	if path != "/api/faster/game" || method != "POST" {
		logger.Panic("archive downloader is attached to a wrong route!")
	}
	downloadRequest := DownloadRequest{}
	err = json.Unmarshal([]byte(event.Body), &downloadRequest)
	if err != nil {
		logger.Error("impossible to unmarshal the request body!")
		err = api.InvalidBody
		return
	}

	notificationMessage := fmt.Sprintf("download games for %s", downloadRequest.Username)
	errFromSendingNotification := postman.SendNotification(requestId, notificationMessage)
	if errFromSendingNotification != nil {
		logger.Error("impossible to send a notification!", zap.Error(errFromSendingNotification))
	}

	if downloadRequest.Username == "" {
		logger.Info("username cannot be empty")
		err = UserNameCannotBeEmpty
		return
	}

	downloadRequest.Username = strings.ToLower(downloadRequest.Username)

	logger = logger.With(zap.String("username", downloadRequest.Username))

	chessDotComMeter := metrics.ChessDotComMeter{
		Namespace:        downloader.metricsNamespace,
		CloudWatchClient: cloudWatchClient,
	}

	logger.Info("checkin user in chess.com ...")
	profileCandidate, err := downloader.checkUser(chessDotComClient, chessDotComMeter, logger, downloadRequest)
	if err != nil {
		return
	}
	if profileCandidate == nil {
		logger.Error("impossible to get the user from chess.com!")
		err = api.ServiceOverloaded
		return
	}

	profile := *profileCandidate

	logger = logger.With(zap.String("userResource", profile.UserResource))

	logger.Info("checking for existing download record...")

	downloadsTable := downloads.DownloadsTable{
		Name:           downloader.downloadsTableName,
		DynamodbClient: dynamodbClient,
	}

	existingDownloadRecord, err := downloadsTable.GetDownloadRecord(downloads.NewDownloadId(profile.UserResource).String())

	if err != nil {
		logger.Error("impossible to get the latest download record!", zap.Error(err))
		return
	}

	now := time.Now()
	if existingDownloadRecord != nil {
		logger.Info("download record found", zap.String("downloadId", existingDownloadRecord.DownloadId.String()))
		responseEvent, err = downloadIdToResponseEvent(existingDownloadRecord.DownloadId.String())
		if err != nil {
			logger.Error("impossible to create the response event!", zap.Error(err))
		}

		return
	}

	logger.Info("no download record found. Downloading...")

	archivesFromChessDotCom, err := getArchivesFromChessDotCom(chessDotComClient, chessDotComMeter, logger, profile)
	if err != nil {
		return
	}

	archivesTable := archives.ArchivesTable{
		Name:           downloader.archivesTableName,
		DynamodbClient: dynamodbClient,
	}

	logger.Info("requesting dynamodb for archives")

	var archivesFromDb []archives.ArchiveRecord

	archivesFromDb, err = archivesTable.GetArchiveRecords(profile.UserResource)

	if err != nil {
		logger.Error("impossible to get archives!", zap.Error(err))
		return
	}

	logger.Info("archives found from database", zap.Int("totalArchivesCount", len(archivesFromDb)))

	missingArchiveUrls := resolveMissingArchives(archivesFromChessDotCom, archivesFromDb)
	partaillyDownloadedArchives := resolvePartiallyDownloadedArchives(archivesFromDb)

	missingArchives, err := downloader.persistMissingArchives(dynamodbClient, logger, profile, missingArchiveUrls)
	if err != nil {
		return
	}

	downloadId := downloads.NewDownloadId(profile.UserResource)
	total := len(missingArchives) + len(partaillyDownloadedArchives)
	downloadRecord := downloads.NewDownloadRecord(downloadId, total, now, downloader.downloadInfoExpiresIn)

	err = downloadsTable.PutDownloadRecord(downloadRecord)

	if err != nil {
		logger.Error("impossible to persist the download record!", zap.Error(err))
		return
	}

	err = downloader.publishDownloadGameCommands(logger, sqsClient, profile, downloadRecord, missingArchives, partaillyDownloadedArchives)
	if err != nil {
		return
	}

	responseEvent, err = downloadIdToResponseEvent(downloadId.String())
	if err != nil {
		logger.Error("impossible to create the response event!", zap.Error(err))
	}

	return
}

func (downloader ArchiveDownloader) checkUser(
	chessDotComClient *http.Client,
	chessDotComMeter metrics.ChessDotComMeter,
	logger *zap.Logger,
	downloadRequest DownloadRequest,
) (profile *ChessDotComProfile, err error) {
	url := downloader.chessDotComUrl + "/pub/player/" + downloadRequest.Username
	logger = logger.With(zap.String("url", url))

	request, err := http.NewRequest("GET", url, bytes.NewBuffer([]byte{}))

	if err != nil {
		logger.Error("impossible to create a request to chess.com!")
		return
	}

	response, err := chessDotComClient.Do(request)
	if err != nil {
		return
	}

	defer response.Body.Close()

	errFromMetricRegistration := chessDotComMeter.ChessDotComStatistics(metrics.GetProfile, response.StatusCode)
	if errFromMetricRegistration != nil {
		logger.Warn("impossible to register the metric ChessDotComStatistics", zap.Error(errFromMetricRegistration))
	}

	responseBodyBytes, err := io.ReadAll(response.Body)
	if err != nil {
		logger.Error("impossible to read the response body from chess.com!", zap.Error(err))
		return
	}

	responseBodyString := string(responseBodyBytes)

	if response.StatusCode == 404 {
		logger.Error("profile not found on chess.com!", zap.String("responseBody", responseBodyString))
		err = ProfileNotFound(downloadRequest)
		return
	}

	if response.StatusCode != 200 {
		logger.Error("unexpected status code from chess.com!", zap.Int("statusCode", response.StatusCode), zap.String("responseBody", responseBodyString))
		err = api.ServiceOverloaded
		return
	}

	profileCandidate := ChessDotComProfile{}
	err = json.Unmarshal([]byte(responseBodyString), &profileCandidate)
	if err != nil {
		logger.Error("impossible to unmarshal the response body from chess.com!", zap.Error(err), zap.String("responseBody", responseBodyString), zap.String("url", url))
		return
	}

	profile = &profileCandidate

	logger.Info("profile found in chess.com")

	return
}

func getArchivesFromChessDotCom(
	chessDotComClient *http.Client,
	chessDotComMeter metrics.ChessDotComMeter,
	logger *zap.Logger,
	profile ChessDotComProfile,
) (archives ChessDotComArchives, err error) {
	url := profile.UserResource + "/games/archives"
	logger = logger.With(zap.String("url", url))
	logger.Info("requesting chess.com for archives")
	request, err := http.NewRequest("GET", url, bytes.NewBuffer([]byte{}))
	if err != nil {
		logger.Error("impossible to create a request to chess.com!")
		return
	}

	response, err := chessDotComClient.Do(request)
	if err != nil {
		logger.Error("impossible to request chess.com!")
		return
	}

	defer response.Body.Close()

	errFromMetricRegistration := chessDotComMeter.ChessDotComStatistics(metrics.GetArchives, response.StatusCode)
	if errFromMetricRegistration != nil {
		logger.Error("impossible to register the metric ChessDotComStatistics", zap.Error(errFromMetricRegistration))
	}

	responseBodyBytes, err := io.ReadAll(response.Body)
	if err != nil {
		logger.Error("impossible to read the response body from chess.com!", zap.Error(err))
		return
	}

	responseBodyString := string(responseBodyBytes)

	if response.StatusCode != 200 {
		logger.Error("unexpected status code from chess.com", zap.Int("statusCode", response.StatusCode), zap.String("responseBody", responseBodyString))
		err = api.ServiceOverloaded
		return
	}

	archives = ChessDotComArchives{}
	err = json.Unmarshal([]byte(responseBodyString), &archives)
	if err != nil {
		logger.Error("impossible to unmarshal the response body from chess.com!", zap.Error(err), zap.String("responseBody", responseBodyString))
		return
	}

	logger.Info("archives found from chess.com", zap.Int("existingArchivesCount", len(archives.Archives)))

	return
}

func resolveMissingArchives(
	archivesFromChessDotCom ChessDotComArchives,
	archivesFromDb []archives.ArchiveRecord,
) (missingArchives []string) {
	existingArchives := make(map[string]archives.ArchiveRecord, len(archivesFromDb))
	for _, archiveFromDb := range archivesFromDb {
		existingArchives[archiveFromDb.Resource] = archiveFromDb
	}

	missingArchives = make([]string, 0)
	for _, archiveFromChessDotCom := range archivesFromChessDotCom.Archives {
		if _, ok := existingArchives[archiveFromChessDotCom]; !ok {
			missingArchives = append(missingArchives, archiveFromChessDotCom)
		}
	}
	return
}

func resolvePartiallyDownloadedArchives(
	archivesFromDb []archives.ArchiveRecord,
) (archivesToDownload []archives.ArchiveRecord) {
	archivesToDownload = make([]archives.ArchiveRecord, 0)
	for _, archiveFromDb := range archivesFromDb {
		if archiveFromDb.DownloadedAt == nil {
			archivesToDownload = append(archivesToDownload, archiveFromDb)
			continue
		}
		archiveHasGamesTill := time.Date(archiveFromDb.Year, time.Month(archiveFromDb.Month), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, 0)
		if archiveFromDb.DownloadedAt.ToTime().Before(archiveHasGamesTill) {
			archivesToDownload = append(archivesToDownload, archiveFromDb)
		}
	}
	return
}

func (downloader ArchiveDownloader) persistMissingArchives(
	dynamodbClient *dynamodb.DynamoDB,
	logger *zap.Logger,
	profile ChessDotComProfile,
	missingArchiveUrls []string,
) (missingArchiveRecords []archives.ArchiveRecord, err error) {
	logger.Info("persisting missing archives", zap.Int("missingArchivesCount", len(missingArchiveUrls)))
	archivesTable := archives.ArchivesTable{
		Name:           downloader.archivesTableName,
		DynamodbClient: dynamodbClient,
	}

	for _, missingArchiveUrl := range missingArchiveUrls {
		logger := logger.With(zap.String("archiveResource", missingArchiveUrl))

		var missingArchiveRecord archives.ArchiveRecord
		missingArchiveRecord, err = archives.FromResource(profile.UserResource, missingArchiveUrl)
		if err != nil {
			logger.Error("impossible to create an archive record!", zap.Error(err))
			return
		}

		missingArchiveRecords = append(missingArchiveRecords, missingArchiveRecord)
	}

	err = archivesTable.PutArchiveRecords(missingArchiveRecords)

	if err != nil {
		logger.Error("impossible to persist the missing archive records", zap.Error(err))
		return
	}

	logger.Info("missing archives persisted", zap.Int("persistedArchivesCount", len(missingArchiveUrls)))
	return
}

func (downloader ArchiveDownloader) publishDownloadGameCommands(
	logger *zap.Logger,
	svc *sqs.SQS,
	profile ChessDotComProfile,
	downloadRecords downloads.DownloadRecord,
	missingArchives []archives.ArchiveRecord,
	shouldBeDownloadedArchives []archives.ArchiveRecord,
) (err error) {
	allArchives := append(shouldBeDownloadedArchives, missingArchives...)
	logger = logger.With(zap.Int("eligibleForDownloadArchivesCount", len(allArchives)))
	logger.Info("publishing download game commands ...")

	for _, archive := range allArchives {
		logger := logger.With(zap.String("archiveResource", archive.Resource))
		command := queue.DownloadGamesCommand{
			UserResource:    profile.UserResource,
			ArchiveMonth:    archive.ArchiveMonth,
			ArchiveResource: archive.Resource,
			DownloadId:      downloadRecords.DownloadId.String(),
		}
		var jsonBody []byte
		jsonBody, err = json.Marshal(command)
		if err != nil {
			logger.Error("impossible to marshal the download game command!", zap.Error(err))
			return err
		}

		_, err = svc.SendMessage(&sqs.SendMessageInput{
			QueueUrl:               aws.String(downloader.downloadGamesQueueUrl),
			MessageBody:            aws.String(string(jsonBody)),
			MessageDeduplicationId: aws.String(archive.Resource),
			MessageGroupId:         aws.String(archive.UserResource),
		})
		if err != nil {
			logger.Error("impossible to publish the download game command!", zap.Error(err))
			return
		}
	}

	logger.Info("download game commands published")
	return
}

func downloadIdToResponseEvent(downloadId string) (responseEvent events.APIGatewayV2HTTPResponse, err error) {
	downloadResponse := DownloadResponse{
		DownloadId: downloadId,
	}

	jsonBody, err := json.Marshal(downloadResponse)
	if err != nil {
		return
	}

	responseEvent = events.APIGatewayV2HTTPResponse{
		StatusCode: 200,
		Body:       string(jsonBody),
		Headers: map[string]string{
			"Content-Type": "application/json",
		},
	}

	return
}
