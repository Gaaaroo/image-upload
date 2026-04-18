package utils

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/disintegration/imaging"
	"golang.org/x/image/webp"
)

// ProcessOptions defines image processing options
type ProcessOptions struct {
	MaxWidth  int
	MaxHeight int
	Quality   int
	Fast      bool // Use faster algorithm for thumbnails
}

// Dimensions holds image dimensions
type Dimensions struct {
	Width  int
	Height int
}

// ProcessImage processes an image: decode, resize, and save
func ProcessImage(src io.Reader, outputPath string, opts ProcessOptions) (*Dimensions, error) {
	// Read all data into buffer
	data, err := io.ReadAll(src)
	if err != nil {
		return nil, fmt.Errorf("failed to read image data: %w", err)
	}

	// Decode image
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		// Try WebP decoder
		img, err = webp.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("failed to decode image: %w", err)
		}
		format = "webp"
	}
	_ = format // unused but kept for debugging

	// Get original dimensions
	bounds := img.Bounds()
	origWidth := bounds.Dx()
	origHeight := bounds.Dy()

	// Calculate new dimensions
	newWidth, newHeight := calculateDimensions(origWidth, origHeight, opts.MaxWidth, opts.MaxHeight)

	// Resize if needed
	if newWidth < origWidth || newHeight < origHeight {
		// Choose algorithm based on speed requirement
		var filter imaging.ResampleFilter
		if opts.Fast {
			filter = imaging.Box // Fast, good for thumbnails
		} else {
			filter = imaging.Linear // Good balance of speed and quality
		}
		img = imaging.Resize(img, newWidth, newHeight, filter)
	}

	// Get final dimensions
	bounds = img.Bounds()
	finalWidth := bounds.Dx()
	finalHeight := bounds.Dy()

	// Create output file
	outFile, err := os.Create(outputPath)
	if err != nil {
		return nil, fmt.Errorf("failed to create output file: %w", err)
	}
	defer outFile.Close()

	// Encode as JPEG (fastest for photos)
	ext := strings.ToLower(filepath.Ext(outputPath))
	if ext == ".png" {
		// PNG is slower, use JPEG instead unless explicitly needed
		err = jpeg.Encode(outFile, img, &jpeg.Options{Quality: opts.Quality})
	} else {
		err = jpeg.Encode(outFile, img, &jpeg.Options{Quality: opts.Quality})
	}

	if err != nil {
		return nil, fmt.Errorf("failed to encode image: %w", err)
	}

	return &Dimensions{
		Width:  finalWidth,
		Height: finalHeight,
	}, nil
}

// ProcessImageFromBytes processes image from byte slice (avoids re-reading file)
func ProcessImageFromBytes(data []byte, outputPath string, opts ProcessOptions) (*Dimensions, error) {
	// Decode image
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		img, err = webp.Decode(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("failed to decode image: %w", err)
		}
	}

	bounds := img.Bounds()
	origWidth := bounds.Dx()
	origHeight := bounds.Dy()

	newWidth, newHeight := calculateDimensions(origWidth, origHeight, opts.MaxWidth, opts.MaxHeight)

	if newWidth < origWidth || newHeight < origHeight {
		var filter imaging.ResampleFilter
		if opts.Fast {
			filter = imaging.Box
		} else {
			filter = imaging.Linear
		}
		img = imaging.Resize(img, newWidth, newHeight, filter)
	}

	bounds = img.Bounds()

	outFile, err := os.Create(outputPath)
	if err != nil {
		return nil, fmt.Errorf("failed to create output file: %w", err)
	}
	defer outFile.Close()

	err = jpeg.Encode(outFile, img, &jpeg.Options{Quality: opts.Quality})
	if err != nil {
		return nil, fmt.Errorf("failed to encode image: %w", err)
	}

	return &Dimensions{
		Width:  bounds.Dx(),
		Height: bounds.Dy(),
	}, nil
}

// calculateDimensions calculates new dimensions while maintaining aspect ratio
func calculateDimensions(origWidth, origHeight, maxWidth, maxHeight int) (int, int) {
	if origWidth <= maxWidth && origHeight <= maxHeight {
		return origWidth, origHeight
	}

	widthRatio := float64(maxWidth) / float64(origWidth)
	heightRatio := float64(maxHeight) / float64(origHeight)

	ratio := widthRatio
	if heightRatio < widthRatio {
		ratio = heightRatio
	}

	return int(float64(origWidth) * ratio), int(float64(origHeight) * ratio)
}
