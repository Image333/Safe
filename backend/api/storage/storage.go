package storage

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// Store deletes clips from object storage.
type Store struct {
	client *minio.Client
	host   string
}

// New builds a MinIO client. The endpoint may be given as host:port or as a URL; the
// scheme decides whether TLS is used and is dropped so a blob_url host can be compared
// with it later.
func New(endpoint, accessKey, secretKey string) (*Store, error) {
	if accessKey == "" || secretKey == "" {
		return nil, fmt.Errorf("identifiants MinIO manquants (MINIO_ACCESS_KEY / MINIO_SECRET_KEY)")
	}

	host, secure := normalizeEndpoint(endpoint)

	client, err := minio.New(host, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: secure,
	})
	if err != nil {
		return nil, fmt.Errorf("client MinIO: %w", err)
	}

	return &Store{client: client, host: host}, nil
}

// normalizeEndpoint splits "https://minio-service:9000" into host and TLS flag.
func normalizeEndpoint(endpoint string) (string, bool) {
	if u, err := url.Parse(endpoint); err == nil && u.Host != "" {
		return u.Host, u.Scheme == "https"
	}

	return endpoint, false
}

// Remove deletes the object a blob URL points at. The URL must target this store's
// endpoint: a clip uploaded somewhere else is not ours to delete.
func (s *Store) Remove(blobURL string) error {
	u, err := url.Parse(blobURL)
	if err != nil {
		return fmt.Errorf("blob_url invalide: %w", err)
	}
	if u.Host != s.host {
		return fmt.Errorf("blob_url hors stockage configuré (%s): %s", s.host, blobURL)
	}

	bucket, object, ok := bucketObject(u.Path)
	if !ok {
		return fmt.Errorf("blob_url sans chemin d'objet: %s", blobURL)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	return s.client.RemoveObject(ctx, bucket, object, minio.RemoveObjectOptions{})
}

// bucketObject splits "/audio-bucket/user/1/clip.m4a" into bucket and object.
func bucketObject(path string) (string, string, bool) {
	trimmed := strings.TrimPrefix(path, "/")
	bucket, object, found := strings.Cut(trimmed, "/")
	if !found || bucket == "" || object == "" {
		return "", "", false
	}

	return bucket, object, true
}
