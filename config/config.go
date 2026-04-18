package config

import (
	"os"
	"strconv"
)

type Config struct {
	// Server
	Port       string
	Production bool
	Prefork    bool
	
	// Upload
	UploadDir   string
	BaseURL     string
	MaxFileSize int
	
	// Image processing
	MaxWidth      int
	MaxHeight     int
	Quality       int
	CreateThumb   bool
	ThumbWidth    int
	
	// Security
	APIKey    string
	RateLimit int
	
	// Allowed types
	AllowedTypes []string
}

func Load() *Config {
	return &Config{
		// Server
		Port:       getEnv("PORT", "3000"),
		Production: getEnvBool("PRODUCTION", false),
		Prefork:    getEnvBool("PREFORK", false), // Disable prefork for Windows compatibility
		
		// Upload
		UploadDir:   getEnv("UPLOAD_DIR", "./uploads"),
		BaseURL:     getEnv("BASE_URL", "http://localhost:3000"),
		MaxFileSize: getEnvInt("MAX_FILE_SIZE", 50*1024*1024), // 50MB
		
		// Image processing
		MaxWidth:    getEnvInt("MAX_WIDTH", 1920),
		MaxHeight:   getEnvInt("MAX_HEIGHT", 1920),
		Quality:     getEnvInt("QUALITY", 85),
		CreateThumb: getEnvBool("CREATE_THUMB", true),
		ThumbWidth:  getEnvInt("THUMB_WIDTH", 400),
		
		// Security
		APIKey:    getEnv("API_KEY", ""),
		RateLimit: getEnvInt("RATE_LIMIT", 100), // requests per minute
		
		// Allowed types
		AllowedTypes: []string{
			"image/jpeg",
			"image/png",
			"image/gif",
			"image/webp",
		},
	}
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func getEnvInt(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		if intVal, err := strconv.Atoi(value); err == nil {
			return intVal
		}
	}
	return defaultValue
}

func getEnvBool(key string, defaultValue bool) bool {
	if value := os.Getenv(key); value != "" {
		if boolVal, err := strconv.ParseBool(value); err == nil {
			return boolVal
		}
	}
	return defaultValue
}
