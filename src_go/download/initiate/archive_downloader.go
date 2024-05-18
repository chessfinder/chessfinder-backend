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
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/parallel_downloads"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/logging"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/metrics"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/notification"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/queue"
	"go.uber.org/zap"
)

const ArchivesPerDownloadingProcessor = 6

type ArchiveDownloader struct {
	fasterDownloadParallelUnits              int
	chessDotComUrl                           string
	awsConfig                                *aws.Config
	archivesTableName                        string
	downloadsTableName                       string
	parallelDownloadsTableName               string
	parallelDownloadsByUserResourceIndexName string
	downloadGamesQueueUrl                    string
	metricsNamespace                         string
	notificationTopicArn                     string
	downloadInfoExpiresIn                    time.Duration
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

	logger = logger.With(zap.String("originalUsername", downloadRequest.Username))

	downloadRequest.Username = strings.TrimSpace(downloadRequest.Username)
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
		err = api.InternalError
		return
	}

	profile := *profileCandidate

	logger = logger.With(zap.String("userResource", profile.UserResource))
	logger = logger.With(zap.Int("fasterDownload", downloader.fasterDownloadParallelUnits))

	now := time.Now()

	existingDownloadRecordId, err := downloader.fetchValidDownloadRecordId(
		profile.UserResource,
		dynamodbClient,
		logger,
	)
	if err != nil {
		return
	}

	if existingDownloadRecordId != nil {
		logger.Info("download record found", zap.String("downloadId", *existingDownloadRecordId))
		responseEvent, err = downloadIdToResponseEvent(*existingDownloadRecordId)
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

	downloadId, err := downloader.persistDownloadRecord(profile.UserResource, now, missingArchives, partaillyDownloadedArchives, dynamodbClient, logger)
	if err != nil {
		return
	}

	err = downloader.publishDownloadGameCommands(logger, sqsClient, profile, downloadId, missingArchives, partaillyDownloadedArchives)
	if err != nil {
		return
	}

	responseEvent, err = downloadIdToResponseEvent(downloadId)
	if err != nil {
		logger.Error("impossible to create the response event!", zap.Error(err))
	}

	return
}

func (downloader ArchiveDownloader) fetchValidDownloadRecordId(
	userResource string,
	dynamodbClient *dynamodb.DynamoDB,
	logger *zap.Logger,
) (downloadId *string, err error) {

	if downloader.fasterDownloadParallelUnits == 0 {
		logger.Info("checking for existing download record...")

		downloadsTable := downloads.DownloadsTable{
			Name:           downloader.downloadsTableName,
			DynamodbClient: dynamodbClient,
		}

		if err != nil {
			logger.Error("impossible to get the latest download record!", zap.Error(err))
			return
		}

		var maybeExistingDownloadRecord *downloads.DownloadRecord
		maybeExistingDownloadRecord, err = downloadsTable.GetDownloadRecord(downloads.NewDownloadId(userResource).String())
		if err != nil {
			logger.Error("impossible to get the download record!", zap.Error(err))
			return
		}
		if maybeExistingDownloadRecord == nil {
			return
		}
		existingDownloadRecordId := maybeExistingDownloadRecord.DownloadId.String()
		downloadId = &existingDownloadRecordId
	} else {
		logger.Info("checking for still valid parallel download record...")
		parallelDownloadsTable := parallel_downloads.DownloadsByUserResourceIndex{
			TableName:      downloader.parallelDownloadsTableName,
			IndexName:      downloader.parallelDownloadsByUserResourceIndexName,
			DynamodbClient: dynamodbClient,
		}

		var maybeExistingDownloadRecord *parallel_downloads.DownloadSummaryRecord
		maybeExistingDownloadRecord, err = parallelDownloadsTable.LatestDownloadSummary(userResource)
		if err != nil {
			logger.Error("impossible to get the latest download record!", zap.Error(err))
			return
		}
		if maybeExistingDownloadRecord == nil {
			return
		}
		existingDownloadRecordId := maybeExistingDownloadRecord.DownloadId.String()
		logger.Info("found existing download record", zap.String("downloadId", existingDownloadRecordId))
		now := time.Now()
		existingDownloadRecordIsValidStill := maybeExistingDownloadRecord.StartAt.ToTime().Add(downloader.downloadInfoExpiresIn)
		if existingDownloadRecordIsValidStill.Before(now) {
			logger.Info("existing download record is not valid anymore", zap.Time("validTill", existingDownloadRecordIsValidStill), zap.Time("now", now))
			return
		}
		downloadId = &existingDownloadRecordId

	}
	return
}

func (downloader ArchiveDownloader) persistDownloadRecord(
	userResource string,
	now time.Time,
	missingArchives []archives.ArchiveRecord,
	partaillyDownloadedArchives []archives.ArchiveRecord,
	dynamodbClient *dynamodb.DynamoDB,
	logger *zap.Logger,
) (downloadId string, err error) {

	logger.Info("persisting download record")

	archives := append(missingArchives, partaillyDownloadedArchives...)
	if downloader.fasterDownloadParallelUnits == 0 {
		downloadsTable := downloads.DownloadsTable{
			Name:           downloader.downloadsTableName,
			DynamodbClient: dynamodbClient,
		}
		downloadRecordId := downloads.NewDownloadId(userResource)
		total := len(archives)
		downloadRecord := downloads.NewDownloadRecord(downloadRecordId, total, now, downloader.downloadInfoExpiresIn)

		err = downloadsTable.PutDownloadRecord(downloadRecord)

		if err != nil {
			logger.Error("impossible to persist the download record!", zap.Error(err))
			return
		}

		downloadId = downloadRecordId.String()
	} else {

		parallelDownloadsTable := parallel_downloads.DownloadsTable{
			Name:           downloader.parallelDownloadsTableName,
			DynamodbClient: dynamodbClient,
		}

		archiveMonths := make([]string, len(archives))
		for i, archive := range archives {
			archiveMonths[i] = archive.ArchiveMonth
		}
		downloadId, err = parallelDownloadsTable.InitiateDownloadRecord(userResource, now, archiveMonths)
		if err != nil {
			logger.Error("impossible to initiate the download record!", zap.Error(err))
			return
		}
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

	if response.StatusCode == 404 || response.StatusCode == 410 {
		logger.Error("profile not found on chess.com!", zap.String("responseBody", responseBodyString))
		err = ProfileNotFound(downloadRequest)
		return
	}

	if response.StatusCode != 200 {
		logger.Error("unexpected status code from chess.com!", zap.Int("statusCode", response.StatusCode), zap.String("responseBody", responseBodyString))
		err = api.InternalError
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
		err = api.InternalError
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
	downloadId string,
	missingArchives []archives.ArchiveRecord,
	shouldBeDownloadedArchives []archives.ArchiveRecord,
) (err error) {
	allArchives := append(shouldBeDownloadedArchives, missingArchives...)
	totalArchivesToDownload := len(allArchives)
	logger = logger.With(zap.Int("eligibleForDownloadArchivesCount", totalArchivesToDownload))
	amountOfParallelDownloadingProcessors := totalArchivesToDownload/ArchivesPerDownloadingProcessor + 1
	amountOfParallelDownloadingProcessors = min(amountOfParallelDownloadingProcessors, downloader.fasterDownloadParallelUnits)

	logger = logger.With(zap.Int("amountOfParallelDownloadingProcessors", amountOfParallelDownloadingProcessors))
	logger.Info("publishing download game commands ...")

	for i, archive := range allArchives {
		logger := logger.With(zap.String("archiveResource", archive.Resource))
		command := queue.DownloadGamesCommand{
			UserResource:    profile.UserResource,
			ArchiveMonth:    archive.ArchiveMonth,
			ArchiveResource: archive.Resource,
			DownloadId:      downloadId,
		}
		var jsonBody []byte
		jsonBody, err = json.Marshal(command)
		if err != nil {
			logger.Error("impossible to marshal the download game command!", zap.Error(err))
			return err
		}
		shardId := 0
		if amountOfParallelDownloadingProcessors > 0 {
			shardId = i % amountOfParallelDownloadingProcessors
		}
		messageGroupId := fmt.Sprintf("%s#%d", archive.UserResource, shardId)
		_, err = svc.SendMessage(&sqs.SendMessageInput{
			QueueUrl:               aws.String(downloader.downloadGamesQueueUrl),
			MessageBody:            aws.String(string(jsonBody)),
			MessageDeduplicationId: aws.String(archive.Resource),
			MessageGroupId:         aws.String(messageGroupId),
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
