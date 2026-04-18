package handlers

import (
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"image-worker/config"
	"image-worker/utils"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// UUID regex pattern for validation
var uuidRegex = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Response structures
type UploadResponse struct {
	Success     bool    `json:"success"`
	URL         string  `json:"url"`
	Thumb       string  `json:"thumb,omitempty"`
	ID          string  `json:"id"`
	Size        int64   `json:"size"`
	AspectRatio float64 `json:"aspect_ratio"`
}

type MultiUploadResponse struct {
	Success bool             `json:"success"`
	Count   int              `json:"count"`
	Files   []UploadResponse `json:"files"`
	Errors  []string         `json:"errors,omitempty"`
}

type ErrorResponse struct {
	Success bool   `json:"success"`
	Error   string `json:"error"`
}

// Upload handles both single and multiple image uploads
// - Field name: "images" (can be 1 or more files)
// - 1 file  → returns single UploadResponse
// - N files → returns MultiUploadResponse with array
func Upload(cfg *config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {
		form, err := c.MultipartForm()
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(ErrorResponse{
				Success: false,
				Error:   "Failed to parse multipart form",
			})
		}

		// Try to get files from "images" field
		files := form.File["images"]

		// If no files found, return error
		if len(files) == 0 {
			return c.Status(fiber.StatusBadRequest).JSON(ErrorResponse{
				Success: false,
				Error:   "No images provided. Use field name: 'images'",
			})
		}

		// SECURITY: Limit max files per request
		maxFilesPerRequest := 10
		if len(files) > maxFilesPerRequest {
			return c.Status(fiber.StatusBadRequest).JSON(ErrorResponse{
				Success: false,
				Error:   fmt.Sprintf("Too many files. Max %d files per request", maxFilesPerRequest),
			})
		}

		// Single file upload - return simple response
		if len(files) == 1 {
			file := files[0]

			// Validate
			if err := validateFile(file, cfg); err != nil {
				return c.Status(fiber.StatusBadRequest).JSON(ErrorResponse{
					Success: false,
					Error:   err.Error(),
				})
			}

			// Process
			result, err := processAndSaveImage(file, cfg)
			if err != nil {
				return c.Status(fiber.StatusInternalServerError).JSON(ErrorResponse{
					Success: false,
					Error:   "Failed to process image: " + err.Error(),
				})
			}

			return c.Status(fiber.StatusOK).JSON(result)
		}

		// Multiple files upload - process concurrently
		maxConcurrent := 5
		if len(files) < maxConcurrent {
			maxConcurrent = len(files)
		}

		var (
			wg      sync.WaitGroup
			mu      sync.Mutex
			results []UploadResponse
			errors  []string
			sem     = make(chan struct{}, maxConcurrent)
		)

		for _, file := range files {
			wg.Add(1)
			go func(file *multipart.FileHeader) {
				defer wg.Done()
				sem <- struct{}{}        // Acquire
				defer func() { <-sem }() // Release

				// Validate
				if err := validateFile(file, cfg); err != nil {
					mu.Lock()
					errors = append(errors, fmt.Sprintf("%s: %s", file.Filename, err.Error()))
					mu.Unlock()
					return
				}

				// Process
				result, err := processAndSaveImage(file, cfg)
				if err != nil {
					mu.Lock()
					errors = append(errors, fmt.Sprintf("%s: %s", file.Filename, err.Error()))
					mu.Unlock()
					return
				}

				mu.Lock()
				results = append(results, *result)
				mu.Unlock()
			}(file)
		}

		wg.Wait()

		return c.Status(fiber.StatusOK).JSON(MultiUploadResponse{
			Success: len(results) > 0,
			Count:   len(results),
			Files:   results,
			Errors:  errors,
		})
	}
}

// validateFile validates a single file
func validateFile(file *multipart.FileHeader, cfg *config.Config) error {
	// Validate content type
	contentType := file.Header.Get("Content-Type")
	if !isAllowedType(contentType, cfg.AllowedTypes) {
		return fmt.Errorf("invalid file type. Allowed: JPEG, PNG, GIF, WebP")
	}

	// Verify magic bytes
	if err := verifyImageMagicBytes(file); err != nil {
		return fmt.Errorf("invalid image file")
	}

	// Validate size
	if file.Size > int64(cfg.MaxFileSize) {
		return fmt.Errorf("file too large. Max: %dMB", cfg.MaxFileSize/1024/1024)
	}

	return nil
}

// DeleteImage handles image deletion
func DeleteImage(cfg *config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {
		id := c.Params("id")
		if id == "" {
			return c.Status(fiber.StatusBadRequest).JSON(ErrorResponse{
				Success: false,
				Error:   "Image ID required",
			})
		}

		// SECURITY: Validate UUID format to prevent path traversal
		if !uuidRegex.MatchString(id) {
			return c.Status(fiber.StatusBadRequest).JSON(ErrorResponse{
				Success: false,
				Error:   "Invalid image ID format",
			})
		}

		// Get absolute path of upload directory
		absUploadDir, err := filepath.Abs(cfg.UploadDir)
		if err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(ErrorResponse{
				Success: false,
				Error:   "Failed to resolve upload directory",
			})
		}

		// Find and delete files matching the UUID
		var deletedFiles []string
		filepath.Walk(absUploadDir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return nil
			}

			// Skip directories
			if info.IsDir() {
				return nil
			}

			// Check if filename matches UUID (main image or thumbnail)
			fileName := info.Name()
			if strings.HasPrefix(fileName, id+".") || strings.HasPrefix(fileName, id+"_thumb.") {
				// Try to delete the file
				if removeErr := os.Remove(path); removeErr == nil {
					deletedFiles = append(deletedFiles, path)
				}
			}
			return nil
		})

		if len(deletedFiles) == 0 {
			return c.Status(fiber.StatusNotFound).JSON(ErrorResponse{
				Success: false,
				Error:   "Image not found",
			})
		}

		return c.Status(fiber.StatusOK).JSON(fiber.Map{
			"success": true,
			"message": fmt.Sprintf("Deleted %d file(s)", len(deletedFiles)),
			"deleted": len(deletedFiles),
		})
	}
}

// processAndSaveImage processes and saves an uploaded image
func processAndSaveImage(file *multipart.FileHeader, cfg *config.Config) (*UploadResponse, error) {
	// Generate UUID for filename
	id := uuid.New().String()

	// Create date-based directory structure
	now := time.Now()
	dateDir := filepath.Join(
		cfg.UploadDir,
		fmt.Sprintf("%d", now.Year()),
		fmt.Sprintf("%02d", now.Month()),
		fmt.Sprintf("%02d", now.Day()),
	)

	if err := os.MkdirAll(dateDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create directory: %w", err)
	}

	// Read file data ONCE (avoid re-reading for thumbnail)
	src, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("failed to open file: %w", err)
	}
	
	fileData, err := io.ReadAll(src)
	src.Close()
	if err != nil {
		return nil, fmt.Errorf("failed to read file: %w", err)
	}

	// Output as JPEG
	ext := ".jpg"
	filename := id + ext
	outputPath := filepath.Join(dateDir, filename)

	// Process main image
	dimensions, err := utils.ProcessImageFromBytes(fileData, outputPath, utils.ProcessOptions{
		MaxWidth:  cfg.MaxWidth,
		MaxHeight: cfg.MaxHeight,
		Quality:   cfg.Quality,
		Fast:      false, // Use better quality for main image
	})
	if err != nil {
		return nil, fmt.Errorf("failed to process image: %w", err)
	}

	// Get file info for size
	fileInfo, _ := os.Stat(outputPath)

	// Build URL path
	relPath, _ := filepath.Rel(cfg.UploadDir, outputPath)
	urlPath := strings.ReplaceAll(relPath, "\\", "/")
	url := fmt.Sprintf("%s/uploads/%s", cfg.BaseURL, urlPath)

	// Calculate aspect ratio (height / width), rounded to 4 decimal places
	aspectRatio := math.Round(float64(dimensions.Height)/float64(dimensions.Width)*10000) / 10000

	result := &UploadResponse{
		Success:     true,
		URL:         url,
		ID:          id,
		Size:        fileInfo.Size(),
		AspectRatio: aspectRatio,
	}

	// Create thumbnail if enabled (reuse fileData, no re-read!)
	if cfg.CreateThumb {
		thumbDir := filepath.Join(dateDir, "thumbs")
		os.MkdirAll(thumbDir, 0755)

		thumbFilename := id + "_thumb" + ext
		thumbPath := filepath.Join(thumbDir, thumbFilename)

		// Use fast algorithm for thumbnail
		utils.ProcessImageFromBytes(fileData, thumbPath, utils.ProcessOptions{
			MaxWidth:  cfg.ThumbWidth,
			MaxHeight: cfg.ThumbWidth,
			Quality:   cfg.Quality - 15, // Lower quality for faster encoding
			Fast:      true,             // Use fast resize algorithm
		})

		thumbRelPath, _ := filepath.Rel(cfg.UploadDir, thumbPath)
		thumbUrlPath := strings.ReplaceAll(thumbRelPath, "\\", "/")
		result.Thumb = fmt.Sprintf("%s/uploads/%s", cfg.BaseURL, thumbUrlPath)
	}

	return result, nil
}

// isAllowedType checks if the content type is allowed
func isAllowedType(contentType string, allowedTypes []string) bool {
	contentType = strings.ToLower(contentType)
	for _, allowed := range allowedTypes {
		if contentType == allowed {
			return true
		}
	}
	return false
}

// SECURITY: Verify file is actually an image by checking magic bytes
func verifyImageMagicBytes(file *multipart.FileHeader) error {
	f, err := file.Open()
	if err != nil {
		return fmt.Errorf("cannot open file")
	}
	defer f.Close()

	buffer := make([]byte, 512)
	n, err := f.Read(buffer)
	if err != nil {
		return fmt.Errorf("cannot read file")
	}

	detectedType := http.DetectContentType(buffer[:n])

	validTypes := map[string]bool{
		"image/jpeg": true,
		"image/png":  true,
		"image/gif":  true,
		"image/webp": true,
	}

	if !validTypes[detectedType] {
		return fmt.Errorf("file is not a valid image (detected: %s)", detectedType)
	}

	return nil
}
