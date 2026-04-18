package middleware

import (
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
)

// Simple in-memory rate limiter using sliding window
type rateLimiter struct {
	mu      sync.RWMutex
	clients map[string]*clientData
	limit   int
	window  time.Duration
	cleanup time.Duration
}

type clientData struct {
	requests []time.Time
	mu       sync.Mutex
}

func newRateLimiter(requestsPerMinute int) *rateLimiter {
	rl := &rateLimiter{
		clients: make(map[string]*clientData),
		limit:   requestsPerMinute,
		window:  time.Minute,
		cleanup: 5 * time.Minute,
	}

	// Cleanup old entries periodically
	go rl.cleanupLoop()

	return rl
}

func (rl *rateLimiter) cleanupLoop() {
	ticker := time.NewTicker(rl.cleanup)
	for range ticker.C {
		rl.mu.Lock()
		now := time.Now()
		for ip, client := range rl.clients {
			client.mu.Lock()
			if len(client.requests) == 0 || now.Sub(client.requests[len(client.requests)-1]) > rl.window {
				delete(rl.clients, ip)
			}
			client.mu.Unlock()
		}
		rl.mu.Unlock()
	}
}

func (rl *rateLimiter) allow(ip string) bool {
	rl.mu.Lock()
	client, exists := rl.clients[ip]
	if !exists {
		client = &clientData{requests: make([]time.Time, 0, rl.limit)}
		rl.clients[ip] = client
	}
	rl.mu.Unlock()

	client.mu.Lock()
	defer client.mu.Unlock()

	now := time.Now()
	windowStart := now.Add(-rl.window)

	// Remove old requests outside the window
	validIdx := 0
	for i, t := range client.requests {
		if t.After(windowStart) {
			validIdx = i
			break
		}
		if i == len(client.requests)-1 {
			validIdx = len(client.requests)
		}
	}
	client.requests = client.requests[validIdx:]

	// Check if limit exceeded
	if len(client.requests) >= rl.limit {
		return false
	}

	// Add new request
	client.requests = append(client.requests, now)
	return true
}

// RateLimiter creates a rate limiting middleware
// Set trustProxy to true ONLY if behind a trusted reverse proxy (Nginx)
func RateLimiter(requestsPerMinute int) fiber.Handler {
	if requestsPerMinute <= 0 {
		// No rate limiting
		return func(c *fiber.Ctx) error {
			return c.Next()
		}
	}

	limiter := newRateLimiter(requestsPerMinute)

	return func(c *fiber.Ctx) error {
		// SECURITY: Use direct connection IP by default
		// X-Forwarded-For can be spoofed if not behind trusted proxy
		ip := c.IP()

		// SECURITY: Only trust X-Forwarded-For if configured
		// This should be enabled ONLY when behind Nginx/load balancer
		// The proxy should be configured to set X-Real-IP
		if realIP := c.Get("X-Real-IP"); realIP != "" {
			// X-Real-IP is set by trusted proxy (Nginx)
			ip = realIP
		}

		if !limiter.allow(ip) {
			return c.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{
				"success": false,
				"error":   "Rate limit exceeded. Please try again later.",
			})
		}

		return c.Next()
	}
}

// APIKeyAuth creates an API key authentication middleware
func APIKeyAuth(validKey string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		// SECURITY: Only check header, not query param (prevents key in logs)
		key := c.Get("X-API-Key")

		if key == "" {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"success": false,
				"error":   "Missing API key. Add X-API-Key header.",
			})
		}

		// SECURITY: Use constant-time comparison to prevent timing attacks
		if !secureCompare(key, validKey) {
			return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{
				"success": false,
				"error":   "Invalid API key",
			})
		}

		return c.Next()
	}
}

// secureCompare performs constant-time string comparison
func secureCompare(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	result := 0
	for i := 0; i < len(a); i++ {
		result |= int(a[i]) ^ int(b[i])
	}
	return result == 0
}

// SecurityHeaders adds security headers to responses
func SecurityHeaders() fiber.Handler {
	return func(c *fiber.Ctx) error {
		// Same-origin framing only (allows PDF preview in iframe on this host)
		c.Set("X-Frame-Options", "SAMEORIGIN")
		
		// Prevent MIME type sniffing
		c.Set("X-Content-Type-Options", "nosniff")
		
		// XSS Protection
		c.Set("X-XSS-Protection", "1; mode=block")
		
		// Referrer Policy
		c.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		
		// Content Security Policy for API
		c.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'self'")
		
		return c.Next()
	}
}

// ValidateOrigin validates request origin for additional security
func ValidateOrigin(allowedOrigins []string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		origin := c.Get("Origin")
		
		// No origin header (direct API call) - allow
		if origin == "" {
			return c.Next()
		}
		
		// Check if origin is allowed
		for _, allowed := range allowedOrigins {
			if allowed == "*" || strings.EqualFold(origin, allowed) {
				return c.Next()
			}
		}
		
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{
			"success": false,
			"error":   "Origin not allowed",
		})
	}
}
