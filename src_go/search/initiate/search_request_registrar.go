package main

import (
	"encoding/json"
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
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/parallel_downloads"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/db/searches"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/logging"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/metrics"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/queue"
	"github.com/chessfinder/chessfinder-faster-backend/src_go/details/zulu"
	"go.uber.org/zap"
)

const UserResourcePrefix = "https://api.chess.com/pub/player/"

type SearchRegistrar struct {
	archivesTableName                        string
	parallelDownloadsTableName               string
	parallelDownloadsByUserResourceIndexName string
	searchesTableName                        string
	searchBoardQueueUrl                      string
	searchInfoExpiresIn                      time.Duration
	metricsNamespace                         string
	awsConfig                                *aws.Config
	validator                                BoardValidator
}

func (registrar *SearchRegistrar) RegisterSearchRequest(event *events.APIGatewayV2HTTPRequest) (responseEvent events.APIGatewayV2HTTPResponse, err error) {
	logger := logging.MustCreateZuluTimeLogger()
	logger = logger.With(zap.String("requestId", event.RequestContext.RequestID))
	defer logger.Sync()

	awsSession, err := session.NewSession(registrar.awsConfig)
	if err != nil {
		logger.Panic("impossible to create an AWS session!")
		return
	}
	dynamodbClient := dynamodb.New(awsSession)
	svc := sqs.New(awsSession)

	method := event.RequestContext.HTTP.Method
	path := event.RequestContext.HTTP.Path

	if path != "/api/faster/board" || method != "POST" {
		logger.Panic("search request registrar is attached to a wrong route!")
		panic("not supported")
	}

	logger = logger.With(zap.String("method", method), zap.String("path", path))

	cloudWatchClient := cloudwatch.New(awsSession)
	searchAttemptMeter := metrics.SearchAttemtMeter{
		Namespace:        registrar.metricsNamespace,
		CloudWatchClient: cloudWatchClient,
	}

	errOfTotalMetricRegistration := searchAttemptMeter.SearchStatistics(metrics.Total)
	if errOfTotalMetricRegistration != nil {
		logger.Error("error while registering total search attempt metric", zap.Error(errOfTotalMetricRegistration))
	}

	searchRequest := SearchRequest{}
	err = json.Unmarshal([]byte(event.Body), &searchRequest)
	if err != nil {
		logger.Error("error while unmarshalling search request", zap.Error(err), zap.String("body", event.Body))
		err = api.InvalidBody
	}

	if searchRequest.Username == "" {
		logger.Info("username cannot be empty")
		err = UserNameCannotBeEmpty
		return
	}

	logger = logger.With(zap.String("originalUsername", searchRequest.Username))

	searchRequest.Username = strings.TrimSpace(searchRequest.Username)

	searchRequest.Username = strings.ToLower(searchRequest.Username)

	logger = logger.With(zap.String("username", searchRequest.Username))
	logger = logger.With(zap.String("board", searchRequest.Board))

	logger.Info("validating board")
	if isValid, _, strangeError := registrar.validator.Validate(event.RequestContext.RequestID, searchRequest.Board, logger); !isValid || strangeError != nil {
		logger.Info("invalid board")
		if strangeError != nil {
			logger.Error("error while validating board", zap.Error(strangeError))
		}
		err = InvalidSearchBoard
		return
	}

	logger.Info("fetching download record ...")
	userResource := UserResourcePrefix + searchRequest.Username

	searchesTable := searches.SearchesTable{
		Name:           registrar.searchesTableName,
		DynamodbClient: dynamodbClient,
	}

	downloadsByUSerResourcesIndex := parallel_downloads.DownloadsByUserResourceIndex{
		IndexName:      registrar.parallelDownloadsByUserResourceIndexName,
		TableName:      registrar.parallelDownloadsTableName,
		DynamodbClient: dynamodbClient,
	}

	maybeExisitngDownload, err := downloadsByUSerResourcesIndex.LatestDownloadSummary(userResource)

	if err != nil {
		logger.Error("error while getting download record", zap.Error(err))
		return
	}

	if maybeExisitngDownload == nil {
		logger.Info("no download record is avaliable")
		err = GamesAreNotDownloaded(searchRequest.Username)
		return
	}

	logger = logger.With(zap.String("downloadId", maybeExisitngDownload.DownloadId.String()))
	logger.Info("download record found")
	exisitngDownloadStartedAt := maybeExisitngDownload.StartAt

	searchId := searches.NewSearchId(userResource, zulu.DateTimeFromTime(exisitngDownloadStartedAt.ToTime()), searchRequest.Board)

	logger = logger.With(zap.String("searchId", searchId.String()))
	logger.Info("looking for exisitng for search record")

	exisitngSearch, err := searchesTable.GetSearchRecord(searchId.String())
	if err != nil {
		logger.Error("error while getting search record", zap.Error(err))
		return
	}

	if exisitngSearch != nil {
		logger.Info("search record found")
		errOfTotalSuccessfulMetricRegistration := searchAttemptMeter.SearchStatistics(metrics.TotalSuccessful)
		if errOfTotalSuccessfulMetricRegistration != nil {
			logger.Error("error while registering total successful search attempt metric", zap.Error(errOfTotalSuccessfulMetricRegistration))
		}
		errOfDuplicateSuccessfulMetricRegistration := searchAttemptMeter.SearchStatistics(metrics.DuplicateSuccessful)
		if errOfDuplicateSuccessfulMetricRegistration != nil {
			logger.Error("error while registering duplicated successful search attempt metric", zap.Error(errOfDuplicateSuccessfulMetricRegistration))
		}
		responseEvent, err = searchIdToResponseEvent(exisitngSearch.SearchId.String())

		if err != nil {
			logger.Error("error while marshalling search response")
		}
		return
	}

	logger.Info("fetching archives from db")
	archives, err :=
		archives.ArchivesTable{
			Name:           registrar.archivesTableName,
			DynamodbClient: dynamodbClient,
		}.GetArchiveRecords(userResource)

	if err != nil {
		return
	}

	downloadedGames := 0
	for _, archive := range archives {
		downloadedGames += archive.Downloaded
	}

	if downloadedGames == 0 {
		logger.Info("no game available")
		err = NoGameAvailable(searchRequest.Username)
		return
	}

	logger = logger.With(zap.String("searchResultId", searchId.String()))
	now := time.Now()

	searchResult := searches.NewSearchRecord(searchId, now, downloadedGames, searchRequest.Username, searchRequest.Board, registrar.searchInfoExpiresIn)

	logger.Info("putting search result")
	err = searchesTable.PutSearchRecord(searchResult)

	if err != nil {
		logger.Error("error while persisting search record", zap.Error(err))
		return
	}

	logger.Info("sending search board command")

	searchBoardCommand := queue.SearchBoardCommand{
		UserResource: userResource,
		SearchId:     searchId.String(),
		Board:        searchRequest.Board,
	}

	searchBoardCommandJson, err := json.Marshal(searchBoardCommand)
	if err != nil {
		logger.Error("error while marshalling search board command")
	}

	sendMessageInput := &sqs.SendMessageInput{
		MessageBody:            aws.String(string(searchBoardCommandJson)),
		QueueUrl:               aws.String(registrar.searchBoardQueueUrl),
		MessageDeduplicationId: aws.String(searchBoardCommand.SearchId),
		MessageGroupId:         aws.String(searchBoardCommand.SearchId),
	}

	_, err = svc.SendMessage(sendMessageInput)
	if err != nil {
		logger.Error("error while sending search board command", zap.Error(err))
	}

	errOfTotalSuccessfulMetricRegistration := searchAttemptMeter.SearchStatistics(metrics.TotalSuccessful)
	if errOfTotalSuccessfulMetricRegistration != nil {
		logger.Error("error while registering total successful search attempt metric", zap.Error(errOfTotalSuccessfulMetricRegistration))
	}

	errOfUniqueSuccessfulMetricRegistration := searchAttemptMeter.SearchStatistics(metrics.DuplicateSuccessful)
	if errOfUniqueSuccessfulMetricRegistration != nil {
		logger.Error("error while registering unique search attempt metric", zap.Error(errOfUniqueSuccessfulMetricRegistration))
	}

	logger.Info("search board command sent")

	responseEvent, err = searchIdToResponseEvent(searchId.String())

	if err != nil {
		logger.Error("error while marshalling search response")
	}

	return
}

func searchIdToResponseEvent(searchId string) (responseEvent events.APIGatewayV2HTTPResponse, err error) {
	searchResponse := SearchResponse{
		SearchId: searchId,
	}

	jsonBody, err := json.Marshal(searchResponse)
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
