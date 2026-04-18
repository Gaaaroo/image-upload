package handlers

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"image-worker/config"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
)

// DocumentUploadResponse is returned for each uploaded document (no image processing).
type DocumentUploadResponse struct {
	Success     bool   `json:"success"`
	URL         string `json:"url"`
	ID          string `json:"id"`
	Size        int64  `json:"size"`
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
}

// MultiDocumentUploadResponse is returned when multiple documents are uploaded.
type MultiDocumentUploadResponse struct {
	Success bool                     `json:"success"`
	Count   int                      `json:"count"`
	Files   []DocumentUploadResponse `json:"files"`
	Errors  []string                 `json:"errors,omitempty"`
}

type docKind string

const (
	docPDF  docKind = "pdf"
	docDOCX docKind = "docx"
	docXLSX docKind = "xlsx"
	docPPTX docKind = "pptx"
	docDOC  docKind = "doc"
	docXLS  docKind = "xls"
	docPPT  docKind = "ppt"
	docODT  docKind = "odt"
	docODS  docKind = "ods"
	docODP  docKind = "odp"
	docTXT  docKind = "txt"
	docCSV  docKind = "csv"
	docRTF  docKind = "rtf"
)

var kindToExt = map[docKind]string{
	docPDF:  ".pdf",
	docDOCX: ".docx",
	docXLSX: ".xlsx",
	docPPTX: ".pptx",
	docDOC:  ".doc",
	docXLS:  ".xls",
	docPPT:  ".ppt",
	docODT:  ".odt",
	docODS:  ".ods",
	docODP:  ".odp",
	docTXT:  ".txt",
	docCSV:  ".csv",
	docRTF:  ".rtf",
}

var kindToMIME = map[docKind]string{
	docPDF:  "application/pdf",
	docDOCX: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	docXLSX: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	docPPTX: "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	docDOC:  "application/msword",
	docXLS:  "application/vnd.ms-excel",
	docPPT:  "application/vnd.ms-powerpoint",
	docODT:  "application/vnd.oasis.opendocument.text",
	docODS:  "application/vnd.oasis.opendocument.spreadsheet",
	docODP:  "application/vnd.oasis.opendocument.presentation",
	docTXT:  "text/plain; charset=utf-8",
	docCSV:  "text/csv; charset=utf-8",
	docRTF:  "application/rtf",
}

// UploadDocuments accepts multipart field "documents" (one or many). Files are stored under
// the same date layout as images and served at GET /uploads/...
func UploadDocuments(cfg *config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {
		form, err := c.MultipartForm()
		if err != nil {
			return c.Status(fiber.StatusBadRequest).JSON(ErrorResponse{
				Success: false,
				Error:   "Failed to parse multipart form",
			})
		}

		files := form.File["documents"]
		if len(files) == 0 {
			return c.Status(fiber.StatusBadRequest).JSON(ErrorResponse{
				Success: false,
				Error:   "No documents provided. Use field name: 'documents'",
			})
		}

		maxFilesPerRequest := 10
		if len(files) > maxFilesPerRequest {
			return c.Status(fiber.StatusBadRequest).JSON(ErrorResponse{
				Success: false,
				Error:   fmt.Sprintf("Too many files. Max %d files per request", maxFilesPerRequest),
			})
		}

		if len(files) == 1 {
			file := files[0]
			if err := validateDocumentFile(file, cfg); err != nil {
				return c.Status(fiber.StatusBadRequest).JSON(ErrorResponse{
					Success: false,
					Error:   err.Error(),
				})
			}
			result, err := processAndSaveDocument(file, cfg)
			if err != nil {
				return c.Status(fiber.StatusInternalServerError).JSON(ErrorResponse{
					Success: false,
					Error:   "Failed to save document: " + err.Error(),
				})
			}
			return c.Status(fiber.StatusOK).JSON(result)
		}

		maxConcurrent := 5
		if len(files) < maxConcurrent {
			maxConcurrent = len(files)
		}

		var (
			wg      sync.WaitGroup
			mu      sync.Mutex
			results []DocumentUploadResponse
			errs    []string
			sem     = make(chan struct{}, maxConcurrent)
		)

		for _, file := range files {
			wg.Add(1)
			go func(file *multipart.FileHeader) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()

				if err := validateDocumentFile(file, cfg); err != nil {
					mu.Lock()
					errs = append(errs, fmt.Sprintf("%s: %s", file.Filename, err.Error()))
					mu.Unlock()
					return
				}
				result, err := processAndSaveDocument(file, cfg)
				if err != nil {
					mu.Lock()
					errs = append(errs, fmt.Sprintf("%s: %s", file.Filename, err.Error()))
					mu.Unlock()
					return
				}
				mu.Lock()
				results = append(results, *result)
				mu.Unlock()
			}(file)
		}

		wg.Wait()

		return c.Status(fiber.StatusOK).JSON(MultiDocumentUploadResponse{
			Success: len(results) > 0,
			Count:   len(results),
			Files:   results,
			Errors:  errs,
		})
	}
}

func validateDocumentFile(file *multipart.FileHeader, cfg *config.Config) error {
	if file.Size > int64(cfg.MaxFileSize) {
		return fmt.Errorf("file too large. Max: %dMB", cfg.MaxFileSize/1024/1024)
	}
	return nil
}

func processAndSaveDocument(file *multipart.FileHeader, cfg *config.Config) (*DocumentUploadResponse, error) {
	src, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("failed to open file: %w", err)
	}
	data, err := io.ReadAll(src)
	src.Close()
	if err != nil {
		return nil, fmt.Errorf("failed to read file: %w", err)
	}

	kind, err := detectDocumentKind(data, file.Filename)
	if err != nil {
		return nil, err
	}

	ext := kindToExt[kind]
	mimeType := kindToMIME[kind]

	id := uuid.New().String()
	now := time.Now()
	dateDir := filepath.Join(
		cfg.UploadDir,
		fmt.Sprintf("%d", now.Year()),
		fmt.Sprintf("%02d", now.Month()),
		fmt.Sprintf("%02d", now.Day()),
		"documents",
	)
	if err := os.MkdirAll(dateDir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create directory: %w", err)
	}

	filename := id + ext
	outputPath := filepath.Join(dateDir, filename)
	if err := os.WriteFile(outputPath, data, 0644); err != nil {
		return nil, fmt.Errorf("failed to write file: %w", err)
	}

	relPath, _ := filepath.Rel(cfg.UploadDir, outputPath)
	urlPath := strings.ReplaceAll(relPath, "\\", "/")
	url := fmt.Sprintf("%s/uploads/%s", cfg.BaseURL, urlPath)

	return &DocumentUploadResponse{
		Success:     true,
		URL:         url,
		ID:          id,
		Size:        int64(len(data)),
		Filename:    file.Filename,
		ContentType: mimeType,
	}, nil
}

func detectDocumentKind(data []byte, filename string) (docKind, error) {
	if len(data) < 8 {
		return "", fmt.Errorf("file too small")
	}

	if bytes.HasPrefix(data, []byte("%PDF")) {
		return docPDF, nil
	}

	if len(data) >= 5 && bytes.HasPrefix(data, []byte("{\\rtf")) {
		return docRTF, nil
	}

	if isZipLocalHeader(data) {
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return "", fmt.Errorf("invalid zip-based document")
		}
		if zipHasEntry(z, "word/document.xml") {
			return docDOCX, nil
		}
		if zipHasEntry(z, "xl/workbook.xml") {
			return docXLSX, nil
		}
		if zipHasEntry(z, "ppt/presentation.xml") {
			return docPPTX, nil
		}
		mt, err := readZipEntry(z, "mimetype")
		if err == nil {
			s := strings.TrimSpace(string(mt))
			switch {
			case strings.Contains(s, "opendocument.text"):
				return docODT, nil
			case strings.Contains(s, "opendocument.spreadsheet"):
				return docODS, nil
			case strings.Contains(s, "opendocument.presentation"):
				return docODP, nil
			}
		}
		return "", fmt.Errorf("unrecognized Office/OpenDocument zip package")
	}

	oleSig := []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}
	if bytes.HasPrefix(data, oleSig) {
		switch strings.ToLower(filepath.Ext(filename)) {
		case ".doc":
			return docDOC, nil
		case ".xls":
			return docXLS, nil
		case ".ppt":
			return docPPT, nil
		default:
			return "", fmt.Errorf("legacy Office files must use .doc, .xls, or .ppt extension")
		}
	}

	if isMostlyText(data) {
		switch strings.ToLower(filepath.Ext(filename)) {
		case ".csv":
			return docCSV, nil
		case ".txt":
			return docTXT, nil
		}
	}

	return "", fmt.Errorf("unsupported document type (allowed: PDF, Word, Excel, PowerPoint, ODF, RTF, TXT, CSV)")
}

func isZipLocalHeader(data []byte) bool {
	if len(data) < 4 {
		return false
	}
	return data[0] == 0x50 && data[1] == 0x4B &&
		(data[2] == 0x03 || data[2] == 0x05 || data[2] == 0x07) &&
		(data[3] == 0x04 || data[3] == 0x06 || data[3] == 0x08)
}

func zipHasEntry(z *zip.Reader, name string) bool {
	want := strings.ToLower(strings.ReplaceAll(name, "\\", "/"))
	for _, f := range z.File {
		got := strings.ToLower(strings.ReplaceAll(f.Name, "\\", "/"))
		if got == want {
			return true
		}
	}
	return false
}

func readZipEntry(z *zip.Reader, name string) ([]byte, error) {
	want := strings.ToLower(strings.ReplaceAll(name, "\\", "/"))
	for _, f := range z.File {
		got := strings.ToLower(strings.ReplaceAll(f.Name, "\\", "/"))
		if got == want {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			b, err := io.ReadAll(rc)
			rc.Close()
			return b, err
		}
	}
	return nil, errors.New("not found")
}

func isMostlyText(data []byte) bool {
	n := len(data)
	if n > 8192 {
		n = 8192
	}
	slice := data[:n]
	if bytes.IndexByte(slice, 0) >= 0 {
		return false
	}
	return utf8.Valid(slice)
}
