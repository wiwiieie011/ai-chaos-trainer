package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"ai-chaos-trainer/internal/models"

	"github.com/redis/go-redis/v9"
)

// SessionRepo — обёртка над Redis для сессий.
type SessionRepo struct {
	rdb *redis.Client
	ttl time.Duration
}

// NewSessionRepo создаёт клиент Redis и пингует его.
func NewSessionRepo(addr, password string, db int, ttl time.Duration) (*SessionRepo, error) {
	rdb := redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: password,
		DB:       db,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("redis ping: %w", err)
	}
	return &SessionRepo{rdb: rdb, ttl: ttl}, nil
}

func sessionKey(id string) string { return "session:" + id }

// Create — сохранить новую сессию.
func (s *SessionRepo) Create(ctx context.Context, id string, sess *models.Session) error {
	b, err := json.Marshal(sess)
	if err != nil {
		return err
	}
	return s.rdb.Set(ctx, sessionKey(id), b, s.ttl).Err()
}

// Get — загрузить сессию и продлить TTL.
func (s *SessionRepo) Get(ctx context.Context, id string) (*models.Session, error) {
	raw, err := s.rdb.Get(ctx, sessionKey(id)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var sess models.Session
	if err := json.Unmarshal(raw, &sess); err != nil {
		return nil, err
	}
	// продлеваем TTL на каждом чтении
	s.rdb.Expire(ctx, sessionKey(id), s.ttl)
	return &sess, nil
}

// Update — перезапись с продлением TTL.
func (s *SessionRepo) Update(ctx context.Context, id string, sess *models.Session) error {
	b, err := json.Marshal(sess)
	if err != nil {
		return err
	}
	return s.rdb.Set(ctx, sessionKey(id), b, s.ttl).Err()
}

// Delete — завершить сессию.
func (s *SessionRepo) Delete(ctx context.Context, id string) error {
	return s.rdb.Del(ctx, sessionKey(id)).Err()
}

// TTL возвращает TTL в секундах (для ответа клиенту).
func (s *SessionRepo) TTL() int { return int(s.ttl.Seconds()) }

// Close корректно закрывает соединение.
func (s *SessionRepo) Close() error { return s.rdb.Close() }
