package storage

import (
	"context"
	"errors"
	"time"
)

const (
	UploadsBucket  = "uploads"
	AvatarsBucket  = "avatars"
	InvoicesBucket = "invoices"
)

var ErrNotFound = errors.New("object not found")

type Storage interface {
	PresignPut(ctx context.Context, bucket, key, contentType string, size int64, ttl time.Duration) (string, error)
	PresignGet(ctx context.Context, bucket, key string, ttl time.Duration) (string, error)
	Copy(ctx context.Context, srcBucket, srcKey, dstBucket, dstKey string) error
	Delete(ctx context.Context, bucket, key string) error
	PublicURL(bucket, key string) string
}
