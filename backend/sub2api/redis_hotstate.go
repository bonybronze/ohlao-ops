package sub2api

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrRedisNil indicates a Redis bulk-string nil reply ($-1).
var ErrRedisNil = errors.New("redis nil")

// RedisTarget identifies a Redis endpoint/credential/DB tuple for pooled connections.
type RedisTarget struct {
	Addr     string
	Password string
	DB       int
}

type pooledRedisConn struct {
	target   RedisTarget
	conn     net.Conn
	reader   *bufio.Reader
	idleFrom time.Time
}

const (
	defaultRedisPoolMaxIdle = 4
	defaultRedisPoolIdleTTL = 60 * time.Second
)

// RedisPool is a lightweight, zero-dependency RESP connection pool used for
// Sub2API runtime hot-state caching.
type RedisPool struct {
	mu      sync.Mutex
	idle    []*pooledRedisConn
	maxIdle int
	idleTTL time.Duration
}

// NewRedisPool creates a bounded idle RESP connection pool.
func NewRedisPool() *RedisPool {
	return &RedisPool{
		maxIdle: defaultRedisPoolMaxIdle,
		idleTTL: defaultRedisPoolIdleTTL,
	}
}

// Close closes all currently idle pooled TCP connections.
func (p *RedisPool) Close() {
	if p == nil {
		return
	}
	p.mu.Lock()
	idle := p.idle
	p.idle = nil
	p.mu.Unlock()
	for _, item := range idle {
		if item != nil && item.conn != nil {
			_ = item.conn.Close()
		}
	}
}

// Get retrieves the string value at key. Returns ("", ErrRedisNil) when absent.
func (p *RedisPool) Get(ctx context.Context, target RedisTarget, key string) (string, error) {
	var raw string
	err := p.withConn(ctx, target, func(conn net.Conn, reader *bufio.Reader) error {
		var cmdErr error
		raw, cmdErr = redisCommandString(conn, reader, "GET", key)
		return cmdErr
	})
	return raw, err
}

// SetEX writes payload at key with the given expiration in seconds.
func (p *RedisPool) SetEX(ctx context.Context, target RedisTarget, key string, payload []byte, ttlSeconds int) error {
	ttl := strconv.Itoa(ttlSeconds)
	val := string(payload)
	return p.withConn(ctx, target, func(conn net.Conn, reader *bufio.Reader) error {
		_, err := redisCommandString(conn, reader, "SET", key, val, "EX", ttl)
		return err
	})
}

func (p *RedisPool) withConn(ctx context.Context, target RedisTarget, fn func(net.Conn, *bufio.Reader) error) error {
	entry, reused, err := p.acquire(ctx, target)
	if err != nil {
		return err
	}
	err = fn(entry.conn, entry.reader)
	if err == nil || errors.Is(err, ErrRedisNil) {
		p.release(entry, true)
		return err
	}
	p.release(entry, false)
	if !reused || ctx.Err() != nil {
		return err
	}
	fresh, dialErr := dialRedisConn(ctx, target)
	if dialErr != nil {
		return dialErr
	}
	retryErr := fn(fresh.conn, fresh.reader)
	p.release(fresh, retryErr == nil || errors.Is(retryErr, ErrRedisNil))
	return retryErr
}

func (p *RedisPool) acquire(ctx context.Context, target RedisTarget) (*pooledRedisConn, bool, error) {
	if strings.TrimSpace(target.Addr) == "" {
		return nil, false, errors.New("SUB2API_REDIS_ADDR is not configured")
	}
	now := time.Now()

	p.mu.Lock()
	var picked *pooledRedisConn
	var stale []*pooledRedisConn
	kept := p.idle[:0]
	for i := len(p.idle) - 1; i >= 0; i-- {
		item := p.idle[i]
		if item == nil || item.conn == nil || now.Sub(item.idleFrom) >= p.idleTTL {
			stale = append(stale, item)
			continue
		}
		if picked == nil && item.target == target {
			picked = item
			continue
		}
		kept = append(kept, item)
	}
	for l, r := 0, len(kept)-1; l < r; l, r = l+1, r-1 {
		kept[l], kept[r] = kept[r], kept[l]
	}
	p.idle = kept
	p.mu.Unlock()

	for _, item := range stale {
		if item != nil && item.conn != nil {
			_ = item.conn.Close()
		}
	}
	if picked != nil {
		_ = picked.conn.SetDeadline(time.Now().Add(2 * time.Second))
		return picked, true, nil
	}
	fresh, err := dialRedisConn(ctx, target)
	if err != nil {
		return nil, false, err
	}
	return fresh, false, nil
}

func (p *RedisPool) release(entry *pooledRedisConn, healthy bool) {
	if entry == nil || entry.conn == nil {
		return
	}
	if !healthy {
		_ = entry.conn.Close()
		return
	}
	_ = entry.conn.SetDeadline(time.Time{})
	entry.idleFrom = time.Now()

	var evicted *pooledRedisConn
	p.mu.Lock()
	if len(p.idle) >= p.maxIdle {
		evicted = p.idle[0]
		copy(p.idle, p.idle[1:])
		p.idle = p.idle[:len(p.idle)-1]
	}
	p.idle = append(p.idle, entry)
	p.mu.Unlock()

	if evicted != nil && evicted.conn != nil {
		_ = evicted.conn.Close()
	}
}

func dialRedisConn(ctx context.Context, target RedisTarget) (*pooledRedisConn, error) {
	if strings.TrimSpace(target.Addr) == "" {
		return nil, errors.New("SUB2API_REDIS_ADDR is not configured")
	}
	dialer := net.Dialer{Timeout: 1200 * time.Millisecond}
	conn, err := dialer.DialContext(ctx, "tcp", target.Addr)
	if err != nil {
		return nil, fmt.Errorf("connect redis: %w", err)
	}
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	reader := bufio.NewReader(conn)
	if target.Password != "" {
		if _, err := redisCommandString(conn, reader, "AUTH", target.Password); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}
	if target.DB > 0 {
		if _, err := redisCommandString(conn, reader, "SELECT", strconv.Itoa(target.DB)); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}
	return &pooledRedisConn{
		target: target,
		conn:   conn,
		reader: reader,
	}, nil
}

func redisCommandString(conn net.Conn, reader *bufio.Reader, args ...string) (string, error) {
	if len(args) == 0 {
		return "", nil
	}
	if _, err := fmt.Fprintf(conn, "*%d\r\n", len(args)); err != nil {
		return "", err
	}
	for _, arg := range args {
		if _, err := fmt.Fprintf(conn, "$%d\r\n%s\r\n", len(arg), arg); err != nil {
			return "", err
		}
	}
	line, err := reader.ReadString('\n')
	if err != nil {
		return "", err
	}
	line = strings.TrimRight(line, "\r\n")
	if strings.HasPrefix(line, "-") {
		return "", errors.New(strings.TrimPrefix(line, "-"))
	}
	if strings.HasPrefix(line, "+") || strings.HasPrefix(line, ":") {
		return strings.TrimPrefix(line, line[:1]), nil
	}
	if strings.HasPrefix(line, "$") {
		size, err := strconv.Atoi(strings.TrimPrefix(line, "$"))
		if err != nil {
			return "", err
		}
		if size < 0 {
			return "", ErrRedisNil
		}
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(reader, buf); err != nil {
			return "", err
		}
		return string(buf[:size]), nil
	}
	return "", fmt.Errorf("unexpected redis response %q", line)
}
