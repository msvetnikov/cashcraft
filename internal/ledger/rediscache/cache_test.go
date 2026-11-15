package rediscache

import (
	"context"
	"crypto/rand"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

func TestRedisExpiry(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("TEST_REDIS_ADDR is unset")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	client := redis.NewClient(&redis.Options{Addr: addr, Password: os.Getenv("TEST_REDIS_PASSWORD")})
	defer client.Close()
	c := New(client)
	key := "cashcraft:expiry-test:" + rand.Text()
	if _, hit, err := c.Get(ctx, key); err != nil || hit {
		t.Fatalf("new key: hit=%v err=%v", hit, err)
	}
	if err := c.Set(ctx, key, []byte("report"), time.Second); err != nil {
		t.Fatal(err)
	}
	data, hit, err := c.Get(ctx, key)
	if err != nil || !hit || string(data) != "report" {
		t.Fatalf("stored key: value=%q hit=%v err=%v", data, hit, err)
	}
	remaining, err := client.PTTL(ctx, key).Result()
	if err != nil || remaining <= 0 || remaining > time.Second {
		t.Fatalf("TTL=%s err=%v", remaining, err)
	}
	time.Sleep(remaining + 25*time.Millisecond)
	if _, hit, err := c.Get(ctx, key); err != nil || hit {
		t.Fatalf("expired key: hit=%v err=%v", hit, err)
	}
}
