package announcement

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

const (
	maxAnnouncementImages = 5
	maxAnnouncementImage  = 2 << 20
)

var (
	ErrImageNotFound = errors.New("announcement image not found")
	ErrImageTooLarge = errors.New("announcement image is too large")
	ErrImageType     = errors.New("announcement image type is invalid")
)

type Image struct {
	ID             bson.ObjectID `bson:"_id,omitempty"`
	AnnouncementID bson.ObjectID `bson:"announcement_id"`
	SourceURL      string        `bson:"source_url,omitempty"`
	ContentType    string        `bson:"content_type"`
	Size           int           `bson:"size"`
	Data           []byte        `bson:"data"`
	CreatedAt      time.Time     `bson:"created_at"`
}

type ImageStore interface {
	Save(ctx context.Context, announcementID bson.ObjectID, data []byte, contentType, sourceURL string) (bson.ObjectID, error)
	Get(ctx context.Context, id bson.ObjectID) (*Image, error)
	Delete(ctx context.Context, id bson.ObjectID) error
}

type MongoImageStore struct {
	collection *mongo.Collection
}

func NewMongoImageStore(db *mongo.Database) *MongoImageStore {
	return &MongoImageStore{collection: db.Collection("announcement_images")}
}

func (s *MongoImageStore) Save(ctx context.Context, announcementID bson.ObjectID, data []byte, contentType, sourceURL string) (bson.ObjectID, error) {
	item := &Image{
		ID:             bson.NewObjectID(),
		AnnouncementID: announcementID,
		SourceURL:      sourceURL,
		ContentType:    contentType,
		Size:           len(data),
		Data:           data,
		CreatedAt:      time.Now().UTC(),
	}
	if _, err := s.collection.InsertOne(ctx, item); err != nil {
		return bson.NilObjectID, fmt.Errorf("insert announcement image: %w", err)
	}
	return item.ID, nil
}

func (s *MongoImageStore) Get(ctx context.Context, id bson.ObjectID) (*Image, error) {
	var item Image
	err := s.collection.FindOne(ctx, bson.M{"_id": id}).Decode(&item)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrImageNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get announcement image: %w", err)
	}
	return &item, nil
}

func (s *MongoImageStore) Delete(ctx context.Context, id bson.ObjectID) error {
	if id.IsZero() {
		return nil
	}
	if _, err := s.collection.DeleteOne(ctx, bson.M{"_id": id}); err != nil {
		return fmt.Errorf("delete announcement image: %w", err)
	}
	return nil
}

// SetImageStore 由 main.go 注入；未注入时采集仍可用，只是不下载图片。
func (s *Service) SetImageStore(images ImageStore) {
	s.images = images
}

func (s *Service) GetImage(ctx context.Context, id bson.ObjectID) (*Image, error) {
	if s.images == nil {
		return nil, ErrImageNotFound
	}
	return s.images.Get(ctx, id)
}

// ReplaceCollectedImages 下载并替换采集通告的图片。
// 网络失败时保留旧图；成功下载至少一张才替换。
func (s *Service) ReplaceCollectedImages(ctx context.Context, owner string, announcementID bson.ObjectID, urls []string) error {
	if s.images == nil {
		return nil
	}
	urls = cleanImageURLs(urls)
	old, err := s.store.Get(ctx, owner, announcementID)
	if err != nil {
		return err
	}
	if len(urls) == 0 {
		if err := s.store.SetImages(ctx, owner, announcementID, nil, nil); err != nil {
			return err
		}
		s.deleteImages(ctx, old.ImageIDs)
		return nil
	}

	paths := make([]string, 0, len(urls))
	ids := make([]bson.ObjectID, 0, len(urls))
	for _, imageURL := range urls {
		data, contentType, err := s.downloadImage(ctx, imageURL)
		if err != nil {
			log.Printf("[announcement] download image failed url=%s: %v", imageURL, err)
			continue
		}
		id, err := s.images.Save(ctx, announcementID, data, contentType, imageURL)
		if err != nil {
			log.Printf("[announcement] save image failed url=%s: %v", imageURL, err)
			continue
		}
		ids = append(ids, id)
		paths = append(paths, "/api/announcement-images/"+id.Hex())
	}
	if len(ids) == 0 {
		// 全部失败：保留旧图，等下次采集重试。
		return nil
	}
	if err := s.store.SetImages(ctx, owner, announcementID, paths, ids); err != nil {
		for _, id := range ids {
			_ = s.images.Delete(ctx, id)
		}
		return err
	}
	keep := make(map[bson.ObjectID]bool, len(ids))
	for _, id := range ids {
		keep[id] = true
	}
	for _, id := range old.ImageIDs {
		if !keep[id] {
			_ = s.images.Delete(ctx, id)
		}
	}
	return nil
}

func (s *Service) deleteImages(ctx context.Context, ids []bson.ObjectID) {
	for _, id := range ids {
		_ = s.images.Delete(ctx, id)
	}
}

func (s *Service) downloadImage(ctx context.Context, imageURL string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "image/*,*/*;q=0.8")
	resp, err := s.imageClient().Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("http %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAnnouncementImage+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxAnnouncementImage {
		return nil, "", ErrImageTooLarge
	}
	contentType := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if contentType == "" {
		contentType = http.DetectContentType(data)
	}
	if !strings.HasPrefix(strings.ToLower(contentType), "image/") {
		return nil, "", ErrImageType
	}
	return data, contentType, nil
}

func (s *Service) imageClient() *http.Client {
	if s.httpClient != nil {
		return s.httpClient
	}
	return &http.Client{Timeout: 15 * time.Second}
}

func cleanImageURLs(urls []string) []string {
	seen := make(map[string]bool, len(urls))
	out := make([]string, 0, len(urls))
	for _, imageURL := range urls {
		imageURL = strings.TrimSpace(imageURL)
		if imageURL == "" || seen[imageURL] {
			continue
		}
		seen[imageURL] = true
		out = append(out, imageURL)
		if len(out) >= maxAnnouncementImages {
			break
		}
	}
	return out
}
