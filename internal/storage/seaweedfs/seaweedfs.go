package seaweedfs

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"school-money-posix/backend/internal/config"
	"school-money-posix/backend/internal/storage"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

type Storage struct {
	client    *s3.Client
	presigner *s3.PresignClient
	publicURL *url.URL
}

func New(ctx context.Context, cfg config.StorageConfig) (*Storage, error) {
	publicURL, err := url.Parse(cfg.PublicEndpoint)
	if err != nil {
		return nil, fmt.Errorf("parse public endpoint: %w", err)
	}

	s := &Storage{
		client:    newClient(cfg, cfg.Endpoint),
		presigner: s3.NewPresignClient(newClient(cfg, cfg.PublicEndpoint)),
		publicURL: publicURL,
	}

	for _, bucket := range []string{storage.UploadsBucket, storage.AvatarsBucket, storage.InvoicesBucket} {
		if _, err := s.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(bucket)}); err != nil {
			return nil, fmt.Errorf("head bucket %q: %w", bucket, err)
		}
	}

	return s, nil
}

func newClient(cfg config.StorageConfig, endpoint string) *s3.Client {
	return s3.New(s3.Options{
		BaseEndpoint:               aws.String(endpoint),
		Region:                     cfg.Region,
		Credentials:                credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, ""),
		UsePathStyle:               true,
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	})
}

func (s *Storage) PresignPut(ctx context.Context, bucket, key, contentType string, size int64, ttl time.Duration) (string, error) {
	req, err := s.presigner.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(bucket),
		Key:           aws.String(key),
		ContentType:   aws.String(contentType),
		ContentLength: aws.Int64(size),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", err
	}
	return req.URL, nil
}

func (s *Storage) PresignGet(ctx context.Context, bucket, key string, ttl time.Duration) (string, error) {
	request, err := s.presigner.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", err
	}
	return request.URL, nil
}

func (s *Storage) Copy(ctx context.Context, srcBucket, srcKey, dstBucket, dstKey string) error {
	source := (&url.URL{Path: srcBucket + "/" + srcKey}).EscapedPath()
	_, err := s.client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket:     aws.String(dstBucket),
		Key:        aws.String(dstKey),
		CopySource: aws.String(source),
	})

	var apiErr smithy.APIError
	if errors.As(err, &apiErr) && apiErr.ErrorCode() == "NoSuchKey" {
		return storage.ErrNotFound
	}
	return err
}

func (s *Storage) Delete(ctx context.Context, bucket, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	return err
}

func (s *Storage) PublicURL(bucket, key string) string {
	return s.publicURL.JoinPath(bucket, key).String()
}
