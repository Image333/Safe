package storage

import (
	"strings"
	"testing"
)

// TestRemove_RefusesForeignHost: a blob_url pointing at another host must not be
// deleted from our bucket — a same-named object there is a coincidence, not our clip.
func TestRemove_RefusesForeignHost(t *testing.T) {
	s := &Store{host: "minio-service:9000"}

	err := s.Remove("http://evil.example/audio-bucket/clip.m4a")
	if err == nil || !strings.Contains(err.Error(), "hors stockage") {
		t.Errorf("refus attendu pour un hôte étranger, obtenu: %v", err)
	}
}

// TestRemove_RefusesMissingObject: a URL holding only the bucket names no object, so
// there is nothing to delete.
func TestRemove_RefusesMissingObject(t *testing.T) {
	s := &Store{host: "minio-service:9000"}

	err := s.Remove("http://minio-service:9000/audio-bucket")
	if err == nil || !strings.Contains(err.Error(), "chemin d'objet") {
		t.Errorf("refus attendu sans objet, obtenu: %v", err)
	}
}

// TestBucketObject: the first path segment is the bucket, the rest is the object key.
func TestBucketObject(t *testing.T) {
	bucket, object, ok := bucketObject("/audio-bucket/user/1/clip.m4a")
	if !ok || bucket != "audio-bucket" || object != "user/1/clip.m4a" {
		t.Errorf("bucket=audio-bucket object=user/1/clip.m4a attendus, obtenu %q/%q", bucket, object)
	}

	if _, _, ok := bucketObject("/audio-bucket/"); ok {
		t.Error("un objet est requis, le bucket seul ne suffit pas")
	}
}

// TestNormalizeEndpoint: an endpoint given as an https URL must still match the host of a
// blob_url, otherwise every delete would be refused as foreign.
func TestNormalizeEndpoint(t *testing.T) {
	host, secure := normalizeEndpoint("https://minio-service:9000")
	if host != "minio-service:9000" || !secure {
		t.Errorf("hôte minio-service:9000 avec TLS attendu, obtenu %q secure=%v", host, secure)
	}

	if host, secure := normalizeEndpoint("minio-service:9000"); host != "minio-service:9000" || secure {
		t.Errorf("hôte sans TLS attendu, obtenu %q secure=%v", host, secure)
	}
}
