package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/cloudwatch"
	"github.com/aws/aws-sdk-go/service/dynamodb"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/archives"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/downloads"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/games"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/parallel_downloads"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/logging"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/metrics"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/notification"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/queue"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/zulu"
	"go.uber.org/zap"
)

type GameDownloader struct {
	downloadsTableName         string
	parallelDownloadsTableName string
	archivesTableName          string
	gamesTableName             string
	metricsNamespace           string
	notificationTopicArn       string
	pgnFilter                  PgnFilter
	downloadInfoExpiresIn      time.Duration
	awsConfig                  *aws.Config
}

func (downloader *GameDownloader) Download(commands events.SQSEvent) (events.SQSEventResponse, error) {
	logger := logging.MustCreateZuluTimeLogger()
	defer logger.Sync()
	failedEvents := queue.ProcessMultiple(commands, downloader, logger)
	return failedEvents, nil
}

func (downloader *GameDownloader) ProcessSingle(
	message *events.SQSMessage,
	logger *zap.Logger,
) (commandProcessed *events.SQSBatchItemFailure, err error) {

	awsSession, err := session.NewSession(downloader.awsConfig)
	if err != nil {
		logger.Error("impossible to create an AWS session!")
		return
	}
	dynamodbClient := dynamodb.New(awsSession)
	chessDotComClient := &http.Client{}
	cloudWatchClient := cloudwatch.New(awsSession)

	postman := notification.NewPostman(awsSession, downloader.notificationTopicArn)

	defer func() {
		if err != nil {
			postman.SendNotification(message.MessageId, err.Error())
		}
	}()

	command := queue.DownloadGamesCommand{}
	err = json.Unmarshal([]byte(message.Body), &command)
	if err != nil {
		logger.Error("impossible to unmarshal the command", zap.Error(err))
		return
	}

	logger = logger.With(zap.String("userResource", command.UserResource))
	logger = logger.With(zap.String("archiveMonth", command.ArchiveMonth))
	logger = logger.With(zap.String("downloadId", command.DownloadId))
	logger.Info("message group id", zap.String("messageGroupId", message.Attributes["MessageGroupId"]))
	logger.Info("Processing command")

	logger = logger.With(zap.String("downloadId", command.DownloadId))

	fasterDownloadIdDetected := false
	if downloadIdPrefix := strings.Split(command.DownloadId, "-")[0]; downloadIdPrefix == parallel_downloads.FasterDownloadIdPrefix {
		fasterDownloadIdDetected = true
	}

	logger = logger.With(zap.Bool("fasterDownload", fasterDownloadIdDetected))

	downloadsTable := downloads.DownloadsTable{
		Name:           downloader.downloadsTableName,
		DynamodbClient: dynamodbClient,
	}

	parallelDownloadsTable := parallel_downloads.DownloadsTable{
		Name:           downloader.parallelDownloadsTableName,
		DynamodbClient: dynamodbClient,
	}

	now := time.Now()
	nowInZulu := db.Zuludatetime(now)

	updateDownloadStatus := func(markAsSuccess bool) (err error) {
		if fasterDownloadIdDetected {
			logger.Info("updating the download status")
			nowInZulu := zulu.DateTimeFromTime(now)
			if markAsSuccess {
				err = parallelDownloadsTable.MarkAsSuccess(command.DownloadId, command.ArchiveMonth, nowInZulu)
			} else {
				err = parallelDownloadsTable.MarkAsFailure(command.DownloadId, command.ArchiveMonth, nowInZulu)
			}
			if err != nil {
				logger.Error("impossible to update the download status", zap.Error(err))
				return
			}
		} else {
			var downloadRecord *downloads.DownloadRecord
			logger.Info("incrementing the download status")
			downloadRecord, err = downloadsTable.GetDownloadRecord(command.DownloadId)

			if err != nil {
				logger.Error("impossible to get the download record", zap.Error(err))
				return
			}

			if downloadRecord == nil {
				logger.Error("download record not found")
				return
			}

			if downloadRecord.Total <= downloadRecord.Done {
				logger.Error("inconsitent download record", zap.Int("total", downloadRecord.Total), zap.Int("done", downloadRecord.Done))
				return
			}

			if markAsSuccess {
				err = downloadsTable.IncrementSuccess(*downloadRecord, nowInZulu, downloader.downloadInfoExpiresIn)
			} else {
				err = downloadsTable.IncrementFailure(*downloadRecord, nowInZulu, downloader.downloadInfoExpiresIn)
			}

			if err != nil {
				logger.Error("impossible to update download record", zap.Error(err))
				return
			}
		}

		return

	}

	archivesTable := archives.ArchivesTable{
		Name:           downloader.archivesTableName,
		DynamodbClient: dynamodbClient,
	}

	gamesTable := games.GamesTable{
		Name:           downloader.gamesTableName,
		DynamodbClient: dynamodbClient,
	}

	unsafeProcessSingle := func() (err error) {
		archiveRecord, err := archivesTable.GetArchiveRecord(command.UserResource, command.ArchiveMonth)

		if err != nil {
			logger.Error("impossible to get the archive record", zap.Error(err))
			return
		}

		if archiveRecord == nil {
			logger.Error("archive record not found")
			errOfIncrement := updateDownloadStatus(true)
			if errOfIncrement != nil {
				logger.Error("impossible to increment the download status", zap.Error(err))
			}
			return
		}

		archiveHasGamesTill := time.Date(archiveRecord.Year, time.Month(archiveRecord.Month), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, 0)
		if archiveRecord.DownloadedAt != nil && !archiveRecord.DownloadedAt.ToTime().Before(archiveHasGamesTill) {
			logger.Info("archive already downloaded")
			errOfIncrement := updateDownloadStatus(true)
			if errOfIncrement != nil {
				logger.Error("impossible to increment the download status", zap.Error(err))
			}
			return
		}

		chessDotComGames := ChessDotComGames{}

		url := command.ArchiveResource
		logger.Info("requesting games", zap.String("url", url))

		downloadGamesRequest, err := http.NewRequest("GET", url, nil)
		if err != nil {
			logger.Error("Error while creating request to download games", zap.Error(err))
			return
		}
		downloadGamesRequest.Header["Accept"] = []string{"application/json"}
		response, err := chessDotComClient.Do(downloadGamesRequest)
		if err != nil {
			logger.Error("impossible to get the games", zap.Error(err))
			return
		}
		defer response.Body.Close()

		chessDotComMeter := metrics.ChessDotComMeter{
			Namespace:        downloader.metricsNamespace,
			CloudWatchClient: cloudWatchClient,
		}

		errFromMetricRegistration := chessDotComMeter.ChessDotComStatistics(metrics.GetGames, response.StatusCode)
		if errFromMetricRegistration != nil {
			logger.Error("impossible to register the metric ChessDotComStatistics", zap.Error(errFromMetricRegistration))
		}

		downloadedGamesMeter := metrics.DownloadMeter{
			Namespace:        downloader.metricsNamespace,
			CloudWatchClient: cloudWatchClient,
		}

		responseBodyBytes, err := io.ReadAll(response.Body)
		if err != nil {
			logger.Error("impossible to read the response body from chess.com!", zap.Error(err))
			return
		}

		responseBodyString := string(responseBodyBytes)

		if response.StatusCode != 200 {
			logger.Error("unexpected status code from chess.com", zap.Int("statusCode", response.StatusCode), zap.String("responseBody", responseBodyString))
			err = errors.New("unexpected status code from chess.com")
			return
		}

		err = json.Unmarshal(responseBodyBytes, &chessDotComGames)
		if err != nil {
			logger.Error("impossible to unmarshal the games", zap.Error(err))
			return
		}

		logger = logger.With(zap.Int("allDownloadedGames", len(chessDotComGames.Games)))

		if len(chessDotComGames.Games) == 0 {
			logger.Info("no games found")
			errOfIncrement := updateDownloadStatus(true)
			if errOfIncrement != nil {
				logger.Error("impossible to increment the download status", zap.Error(err))
			}
			return
		}

		errOfDownloadedGamesMetricRegistration := downloadedGamesMeter.SearchStatistics(len(chessDotComGames.Games))
		if errOfDownloadedGamesMetricRegistration != nil {
			logger.Error("error while registering amount of downloaded games metric", zap.Error(errOfDownloadedGamesMetricRegistration))
		}

		var latestDownloadedGameRecord *games.GameRecord
		if archiveRecord.Downloaded > 0 {
			latestDownloadedGameRecord, err =
				gamesTable.QueryByEndTimestamp(command.UserResource, command.ArchiveMonth)

			if err != nil {
				logger.Error("impossible to get the latest downloaded game", zap.Error(err))
				return
			}
		}

		missingGameRecords := []games.GameRecord{}
		for _, chessDotComGame := range chessDotComGames.Games {
			isGameMissing := latestDownloadedGameRecord == nil || (latestDownloadedGameRecord != nil && chessDotComGame.EndTime > latestDownloadedGameRecord.EndTimestamp)
			if isGameMissing {
				pgnString, errFromFiltering := downloader.pgnFilter.Filter(chessDotComGame.Pgn)
				if errFromFiltering != nil {
					logger.Warn("impossible to filter the pgn", zap.Error(errFromFiltering))
					pgnString = chessDotComGame.Pgn
				}
				gameRecord := games.NewGameRecord(
					command.UserResource,
					command.ArchiveMonth,
					chessDotComGame.Url,
					pgnString,
					chessDotComGame.EndTime,
				)
				missingGameRecords = append(missingGameRecords, gameRecord)
			}
		}

		logger = logger.With(zap.Int("missingGames", len(missingGameRecords)))
		logger.Info("persisiting missing games")

		err = games.GamesTable{
			Name:           downloader.gamesTableName,
			DynamodbClient: dynamodbClient,
		}.PutGameRecords(missingGameRecords)

		if err != nil {
			logger.Error("impossible to persist the missing game records", zap.Error(err))
			return
		}

		archiveRecord.DownloadedAt = &nowInZulu
		archiveRecord.Downloaded += int(len(missingGameRecords))

		logger.Info("updating the archive record")

		err = archivesTable.PutArchiveRecord(*archiveRecord)

		if err != nil {
			logger.Error("impossible to update the archive record", zap.Error(err))
			return
		}

		errOfIncrement := updateDownloadStatus(true)
		if errOfIncrement != nil {
			logger.Error("impossible to increment the download status", zap.Error(err))
		}

		return
	}

	err = unsafeProcessSingle()
	if err != nil {
		logger.Error("impossible to process the command", zap.Error(err))
		errOfIncrement := updateDownloadStatus(false)
		if errOfIncrement != nil {
			logger.Error("impossible to increment the download status", zap.Error(err))
		}
		return
	}

	return
}
