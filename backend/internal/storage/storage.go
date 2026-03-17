package storage

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/url"
	"time"

	"github.com/akive/xallet/backend/internal/config"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type Storage struct {
	client     *minio.Client
	bucketName string
	endpoint   string
	useSSL     bool
}

func NewStorage(cfg config.Config) (*Storage, error) {
	// Initialize minio client object.
	minioClient, err := minio.New(cfg.S3Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.S3AccessKey, cfg.S3SecretKey, ""),
		Secure: cfg.S3UseSSL,
		Region: cfg.S3Region,
	})
	if err != nil {
		return nil, err
	}

	// Make sure the bucket exists.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	exists, err := minioClient.BucketExists(ctx, cfg.S3Bucket)
	if err != nil {
		return nil, err
	}
	if !exists {
		err = minioClient.MakeBucket(ctx, cfg.S3Bucket, minio.MakeBucketOptions{Region: cfg.S3Region})
		if err != nil {
			return nil, err
		}
		log.Printf("Successfully created bucket %s\n", cfg.S3Bucket)
	}

	return &Storage{
		client:     minioClient,
		bucketName: cfg.S3Bucket,
		endpoint:   cfg.S3Endpoint,
		useSSL:     cfg.S3UseSSL,
	}, nil
}

func (s *Storage) Upload(ctx context.Context, objectName string, reader io.Reader, objectSize int64, contentType string) (string, error) {
	info, err := s.client.PutObject(ctx, s.bucketName, objectName, reader, objectSize, minio.PutObjectOptions{
		ContentType: contentType,
	})
	if err != nil {
		return "", err
	}

	log.Printf("Successfully uploaded %s of size %d\n", objectName, info.Size)

	// Return the public URL if possible or just the key
	// For now, let's construct a simple URL or use PresignedGetObject if it's private.
	// If the bucket is public-read, we can just return the URL.
	
	scheme := "http"
	if s.useSSL {
		scheme = "https"
	}
	
	return fmt.Sprintf("%s://%s/%s/%s", scheme, s.endpoint, s.bucketName, objectName), nil
}

func (s *Storage) GetPresignedURL(ctx context.Context, objectName string, expires time.Duration) (*url.URL, error) {
	return s.client.PresignedGetObject(ctx, s.bucketName, objectName, expires, nil)
}
