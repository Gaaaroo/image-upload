package main

import (
	"log"
	"os"
	"runtime"
	"time"

	"image-worker/config"
	"image-worker/handlers"
	"image-worker/middleware"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/joho/godotenv"
)

func main() {
	// Load .env file
	godotenv.Load()

	// Load config
	cfg := config.Load()

	// Use all CPU cores
	runtime.GOMAXPROCS(runtime.NumCPU())

	// Create uploads directory
	if err := os.MkdirAll(cfg.UploadDir, 0755); err != nil {
		log.Fatal("Failed to create upload directory:", err)
	}

	// Initialize Fiber with optimized config
	app := fiber.New(fiber.Config{
		// Performance optimizations
		Prefork:       cfg.Prefork,
		ServerHeader:  "", // SECURITY: Hide server header
		StrictRouting: false,
		CaseSensitive: false,

		// Body limit for uploads (default 50MB)
		BodyLimit: cfg.MaxFileSize,

		// Reduce memory allocation
		ReduceMemoryUsage: false,

		// Disable startup message in production
		DisableStartupMessage: cfg.Production,

		// SECURITY: Custom error handler to hide internal errors
		ErrorHandler: func(c *fiber.Ctx, err error) error {
			code := fiber.StatusInternalServerError
			if e, ok := err.(*fiber.Error); ok {
				code = e.Code
			}
			return c.Status(code).JSON(fiber.Map{
				"success": false,
				"error":   "An error occurred",
			})
		},
	})

	// SECURITY: Add security headers
	app.Use(middleware.SecurityHeaders())

	// Middleware
	app.Use(recover.New())

	// Logger (only in development)
	if !cfg.Production {
		app.Use(logger.New(logger.Config{
			Format: "${time} | ${status} | ${latency} | ${ip} | ${method} ${path}\n",
		}))
	}

	// CORS configuration
	// SECURITY: In production, specify exact origins instead of "*"
	allowedOrigins := "*"
	if cfg.Production {
		// In production, set ALLOWED_ORIGINS env variable
		// Example: ALLOWED_ORIGINS=https://myapp.com,https://admin.myapp.com
		if origins := os.Getenv("ALLOWED_ORIGINS"); origins != "" {
			allowedOrigins = origins
		}
	}

	app.Use(cors.New(cors.Config{
		AllowOrigins:     allowedOrigins,
		AllowMethods:     "GET,POST,DELETE",
		AllowHeaders:     "Origin, Content-Type, Accept, X-API-Key",
		AllowCredentials: false,
		MaxAge:           86400, // 24 hours
	}))

	// Rate limiting
	app.Use(middleware.RateLimiter(cfg.RateLimit))

	// Serve static files (uploaded images)
	app.Static("/uploads", cfg.UploadDir, fiber.Static{
		Compress:      true,
		ByteRange:     true,
		Browse:        false, // SECURITY: Disable directory listing
		CacheDuration: 24 * time.Hour,
	})

	// Serve docs/test page
	app.Static("/", "./static", fiber.Static{
		Index:    "index.html",
		Compress: true,
	})

	// API routes
	api := app.Group("/api")

	// Health check (public)
	api.Get("/health", func(c *fiber.Ctx) error {
		return c.JSON(fiber.Map{
			"status":  "ok",
			"version": "1.1.0",
		})
	})

	// Upload routes (protected)
	upload := api.Group("/upload")

	// SECURITY: API key authentication (required in production)
	if cfg.APIKey != "" {
		upload.Use(middleware.APIKeyAuth(cfg.APIKey))
	} else if cfg.Production {
		log.Fatal("SECURITY ERROR: API_KEY must be set in production mode!")
	}

	// Single API for both single and multiple uploads
	// Field name: "images" (can be 1 or more files)
	upload.Post("/", handlers.Upload(cfg))
	// Documents: PDF, Word, Excel, PowerPoint, ODF, RTF, TXT, CSV — field name: "documents"
	upload.Post("/documents", handlers.UploadDocuments(cfg))
	upload.Delete("/:id", handlers.DeleteImage(cfg))

	// Start server
	log.Printf("🚀 Image Worker starting on port %s", cfg.Port)
	log.Printf("📁 Upload directory: %s", cfg.UploadDir)
	log.Printf("🌐 Base URL: %s", cfg.BaseURL)
	log.Printf("🔒 API Key: %s", maskAPIKey(cfg.APIKey))
	log.Printf("🚦 Rate Limit: %d req/min", cfg.RateLimit)

	if err := app.Listen(":" + cfg.Port); err != nil {
		log.Fatal("Failed to start server:", err)
	}
}

// maskAPIKey hides most of the API key in logs
func maskAPIKey(key string) string {
	if key == "" {
		return "DISABLED (not secure!)"
	}
	if len(key) <= 8 {
		return "***"
	}
	return key[:4] + "****" + key[len(key)-4:]
}
