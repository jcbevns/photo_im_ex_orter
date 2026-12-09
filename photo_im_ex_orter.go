package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/md5"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type PhotoProcessor struct {
	scriptDir      string
	allPhotosDir   string
	doneDir        string
	logFile        *os.File
	logger         *log.Logger
	existingHashes map[string]bool
	hashMutex      sync.RWMutex
}

func NewPhotoProcessor(scriptDir, photosDir string) (*PhotoProcessor, error) {
	// Create log file
	logPath := filepath.Join(scriptDir, "photo_processor.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return nil, fmt.Errorf("failed to create log file: %v", err)
	}

	logger := log.New(logFile, "", 0) // No default timestamp, we'll add our own

	return &PhotoProcessor{
		scriptDir:      scriptDir,
		allPhotosDir:   filepath.Join(scriptDir, photosDir),
		doneDir:        filepath.Join(scriptDir, "done"),
		logFile:        logFile,
		logger:         logger,
		existingHashes: make(map[string]bool),
	}, nil
}

func (pp *PhotoProcessor) Close() {
	if pp.logFile != nil {
		pp.logFile.Close()
	}
}

func (pp *PhotoProcessor) logToConsole(message string) {
	timestamp := time.Now().Format("2006-01-02 15:04:05")
	fmt.Printf("[%s] %s\n", timestamp, message)
}

func (pp *PhotoProcessor) logMessage(message string) {
	timestamp := time.Now().Format("2006-01-02 15:04:05")
	logEntry := fmt.Sprintf("[%s] %s", timestamp, message)
	pp.logger.Println(logEntry)
	fmt.Println(logEntry)
}

func (pp *PhotoProcessor) logSeparator() {
	separator := strings.Repeat("=", 80)
	pp.logger.Println(separator)
}

func (pp *PhotoProcessor) getFileHash(filePath string) (string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer file.Close()

	hash := md5.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func (pp *PhotoProcessor) printAllPhotosDetails() error {
	pp.logMessage("=== ALL_PHOTOS Directory Details ===")

	if _, err := os.Stat(pp.allPhotosDir); os.IsNotExist(err) {
		pp.logMessage("ALL_PHOTOS directory does not exist yet")
		return nil
	}

	var totalFiles int
	var totalSize int64
	var photosByExt = make(map[string]int)
	var sizeByExt = make(map[string]int64)

	err := filepath.Walk(pp.allPhotosDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		if !info.IsDir() && pp.isPhotoFile(info.Name()) {
			totalFiles++
			totalSize += info.Size()

			ext := strings.ToLower(filepath.Ext(info.Name()))
			photosByExt[ext]++
			sizeByExt[ext] += info.Size()

			// Log first few files as examples
			if totalFiles <= 5 {
				modTime := info.ModTime().Format("2006-01-02 15:04:05")
				pp.logMessage(fmt.Sprintf("  Sample file: %s (Size: %d bytes, Modified: %s)",
					filepath.Base(path), info.Size(), modTime))
			}
		}

		return nil
	})

	if err != nil {
		return err
	}

	pp.logMessage(fmt.Sprintf("Total photos/videos: %d", totalFiles))
	pp.logMessage(fmt.Sprintf("Total size: %.2f MB (%.2f GB)",
		float64(totalSize)/(1024*1024), float64(totalSize)/(1024*1024*1024)))

	pp.logMessage("Files by extension:")
	for ext, count := range photosByExt {
		sizeMB := float64(sizeByExt[ext]) / (1024 * 1024)
		pp.logMessage(fmt.Sprintf("  %s: %d files (%.2f MB)", ext, count, sizeMB))
	}

	return nil
}

func (pp *PhotoProcessor) moveArchivesToDone(archives []string) error {
	if err := os.MkdirAll(pp.doneDir, 0755); err != nil {
		return err
	}

	pp.logMessage("Moving processed archives to done folder...")

	for _, archive := range archives {
		filename := filepath.Base(archive)
		destPath := filepath.Join(pp.doneDir, filename)

		// Generate unique filename if file already exists in done folder
		counter := 1
		//originalDestPath := destPath
		for {
			if _, err := os.Stat(destPath); os.IsNotExist(err) {
				break
			}
			ext := filepath.Ext(filename)
			name := strings.TrimSuffix(filename, ext)
			destPath = filepath.Join(pp.doneDir, fmt.Sprintf("%s_%d%s", name, counter, ext))
			counter++
		}

		if err := os.Rename(archive, destPath); err != nil {
			pp.logMessage(fmt.Sprintf("Warning: Could not move %s to done folder: %v", filename, err))
		} else {
			pp.logMessage(fmt.Sprintf("Moved %s to done folder", filename))
		}
	}

	return nil
}

func (pp *PhotoProcessor) isPhotoFile(filename string) bool {
	photoExtensions := map[string]bool{
		".jpg": true, ".jpeg": true, ".png": true, ".gif": true,
		".bmp": true, ".tiff": true, ".tif": true, ".webp": true,
		".heic": true, ".heif": true, ".raw": true, ".cr2": true,
		".nef": true, ".arw": true, ".mp4": true, ".mov": true,
		".avi": true, ".mkv": true, ".webm": true, ".m4v": true,
		".3gp": true,
	}

	ext := strings.ToLower(filepath.Ext(filename))
	return photoExtensions[ext] && !strings.HasSuffix(strings.ToLower(filename), ".json")
}

func (pp *PhotoProcessor) extractTarGz(archivePath, destDir string) error {
	pp.logMessage(fmt.Sprintf("Extracting %s...", filepath.Base(archivePath)))

	file, err := os.Open(archivePath)
	if err != nil {
		return err
	}
	defer file.Close()

	var reader io.Reader = file
	name := strings.ToLower(archivePath)
	if strings.HasSuffix(name, ".tar.gz") || strings.HasSuffix(name, ".tgz") {
		gzReader, err := gzip.NewReader(file)
		if err != nil {
			return err
		}
		defer gzReader.Close()
		reader = gzReader
	}

	tarReader := tar.NewReader(reader)

	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}

		destPath := filepath.Join(destDir, header.Name)

		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(destPath, os.FileMode(header.Mode)); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
				return err
			}

			outFile, err := os.Create(destPath)
			if err != nil {
				return err
			}

			if _, err := io.Copy(outFile, tarReader); err != nil {
				outFile.Close()
				return err
			}
			outFile.Close()

			if err := os.Chmod(destPath, os.FileMode(header.Mode)); err != nil {
				return err
			}
		}
	}

	pp.logMessage(fmt.Sprintf("Successfully extracted %s", filepath.Base(archivePath)))
	return nil
}

func (pp *PhotoProcessor) extractZip(archivePath, destDir string) error {
	pp.logMessage(fmt.Sprintf("Extracting %s...", filepath.Base(archivePath)))

	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return err
	}
	defer reader.Close()

	for _, file := range reader.File {
		destPath := filepath.Join(destDir, file.Name)

		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(destPath, file.FileInfo().Mode()); err != nil {
				return err
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
			return err
		}

		srcFile, err := file.Open()
		if err != nil {
			return err
		}

		destFile, err := os.OpenFile(destPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, file.FileInfo().Mode())
		if err != nil {
			srcFile.Close()
			return err
		}

		if _, err := io.Copy(destFile, srcFile); err != nil {
			srcFile.Close()
			destFile.Close()
			return err
		}

		srcFile.Close()
		destFile.Close()
	}

	pp.logMessage(fmt.Sprintf("Successfully extracted %s", filepath.Base(archivePath)))
	return nil
}

func (pp *PhotoProcessor) extractArchive(archivePath, destDir string) error {
	ext := strings.ToLower(filepath.Ext(archivePath))
	name := strings.ToLower(filepath.Base(archivePath))

	if ext == ".zip" {
		return pp.extractZip(archivePath, destDir)
	} else if strings.HasSuffix(name, ".tar.gz") || strings.HasSuffix(name, ".tgz") || ext == ".tar" {
		return pp.extractTarGz(archivePath, destDir)
	}

	return fmt.Errorf("unsupported archive format: %s", archivePath)
}

func (pp *PhotoProcessor) findArchiveFiles() ([]string, error) {
	var archives []string

	entries, err := os.ReadDir(pp.scriptDir)
	if err != nil {
		return nil, err
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		name := strings.ToLower(entry.Name())
		if strings.HasSuffix(name, ".zip") ||
			strings.HasSuffix(name, ".tar.gz") ||
			strings.HasSuffix(name, ".tgz") ||
			strings.HasSuffix(name, ".tar") {
			archives = append(archives, filepath.Join(pp.scriptDir, entry.Name()))
		}
	}

	return archives, nil
}

func (pp *PhotoProcessor) findPhotoFiles(dir string) ([]string, error) {
	var photos []string

	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		if !info.IsDir() && pp.isPhotoFile(info.Name()) {
			photos = append(photos, path)
		}

		return nil
	})

	return photos, err
}

func (pp *PhotoProcessor) buildExistingPhotosIndex() error {
	pp.logMessage("Building index of existing photos...")

	if err := os.MkdirAll(pp.allPhotosDir, 0755); err != nil {
		return err
	}

	existingFiles, err := pp.findPhotoFiles(pp.allPhotosDir)
	if err != nil {
		return err
	}
	total := len(existingFiles)
	workerCount := 8 // Number of concurrent hashers
	fileCh := make(chan string, workerCount)
	doneCh := make(chan struct{})
	var wg sync.WaitGroup

	// Worker goroutines
	for w := 0; w < workerCount; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for filePath := range fileCh {
				hash, err := pp.getFileHash(filePath)
				if err == nil {
					pp.hashMutex.Lock()
					pp.existingHashes[hash] = true
					pp.hashMutex.Unlock()
				} else {
					pp.logToConsole(fmt.Sprintf("Error hashing %s: %v", filePath, err))
				}
			}
		}()
	}

	// Feed files to workers
	go func() {
		for i, filePath := range existingFiles {
			if (i+1)%100 == 0 || i+1 == total {
				pp.logToConsole(fmt.Sprintf("Indexing existing photos: %d/%d", i+1, total))
			}
			fileCh <- filePath
		}
		close(fileCh)
	}()

	// Wait for workers to finish
	go func() {
		wg.Wait()
		close(doneCh)
	}()
	<-doneCh

	pp.logMessage(fmt.Sprintf("Indexed %d existing photos", len(pp.existingHashes)))
	return nil
}

func (pp *PhotoProcessor) copyNewPhotos(sourceFiles []string) (int, error) {
	copiedCount := 0
	skippedCount := 0
	total := len(sourceFiles)

	for i, sourceFile := range sourceFiles {
		if (i+1)%50 == 0 || i+1 == total {
			pp.logToConsole(fmt.Sprintf("Processing photos: %d/%d (Copied: %d, Skipped: %d)",
				i+1, total, copiedCount, skippedCount))
		}

		sourceHash, err := pp.getFileHash(sourceFile)
		if err != nil {
			pp.logToConsole(fmt.Sprintf("Error hashing %s: %v", sourceFile, err))
			continue
		}

		pp.hashMutex.RLock()
		exists := pp.existingHashes[sourceHash]
		pp.hashMutex.RUnlock()

		if exists {
			skippedCount++
			continue
		}

		// Generate unique filename if needed
		filename := filepath.Base(sourceFile)
		destFile := filepath.Join(pp.allPhotosDir, filename)
		counter := 1

		for {
			if _, err := os.Stat(destFile); os.IsNotExist(err) {
				break
			}

			ext := filepath.Ext(filename)
			name := strings.TrimSuffix(filename, ext)
			destFile = filepath.Join(pp.allPhotosDir, fmt.Sprintf("%s_%d%s", name, counter, ext))
			counter++
		}

		// Copy the file
		if err := pp.copyFile(sourceFile, destFile); err != nil {
			pp.logToConsole(fmt.Sprintf("Error copying %s: %v", sourceFile, err))
			continue
		}

		pp.hashMutex.Lock()
		pp.existingHashes[sourceHash] = true
		pp.hashMutex.Unlock()

		copiedCount++
	}

	return copiedCount, nil
}

func (pp *PhotoProcessor) copyFile(src, dst string) error {
	sourceFile, err := os.Open(src)
	if err != nil {
		return err
	}
	defer sourceFile.Close()

	destFile, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer destFile.Close()

	if _, err := io.Copy(destFile, sourceFile); err != nil {
		return err
	}

	// Copy file permissions
	sourceInfo, err := os.Stat(src)
	if err != nil {
		return err
	}

	return os.Chmod(dst, sourceInfo.Mode())
}

func (pp *PhotoProcessor) Process() error {
	// Log session start
	pp.logSeparator()
	pp.logMessage("Google Photos Export Processor - Session Started")
	hashType := "MD5"
	pp.logMessage(fmt.Sprintf("Hash algorithm: %s", hashType))

	// Print initial ALL_PHOTOS details
	if err := pp.printAllPhotosDetails(); err != nil {
		return err
	}

	// Find archive files
	archives, err := pp.findArchiveFiles()
	if err != nil {
		return err
	}

	if len(archives) == 0 {
		pp.logMessage("No archive files found in script directory!")
		pp.logMessage("Supported formats: .zip, .tar.gz, .tgz, .tar")
		return nil
	}

	pp.logMessage(fmt.Sprintf("Found %d archive file(s)", len(archives)))
	for _, archive := range archives {
		pp.logMessage(fmt.Sprintf("  - %s", filepath.Base(archive)))
	}

	// Create temporary extraction directory
	tempDir := filepath.Join(pp.scriptDir, "temp_extraction")
	if err := os.MkdirAll(tempDir, 0755); err != nil {
		return err
	}
	defer os.RemoveAll(tempDir)

	// Extract all archives, track successful ones (sequential)
	successfulArchives := []string{}
	for _, archive := range archives {
		if err := pp.extractArchive(archive, tempDir); err != nil {
			pp.logToConsole(fmt.Sprintf("Error extracting %s: %v", archive, err))
			continue
		}
		successfulArchives = append(successfulArchives, archive)
	}

	// Find all photo files in extracted content
	pp.logMessage("Scanning for photo files...")
	photoFiles, err := pp.findPhotoFiles(tempDir)
	if err != nil {
		return err
	}

	pp.logMessage(fmt.Sprintf("Found %d photo/video files", len(photoFiles)))

	if len(photoFiles) == 0 {
		pp.logMessage("No photo files found in archives!")
		if len(successfulArchives) > 0 {
			if err := pp.moveArchivesToDone(successfulArchives); err != nil {
				pp.logMessage(fmt.Sprintf("Error moving archives: %v", err))
			}
		}
		return nil
	}

	// Build index of existing photos
	if err := pp.buildExistingPhotosIndex(); err != nil {
		return err
	}

	// Copy new photos (sequential)
	pp.logMessage(fmt.Sprintf("Copying new photos to %s...", pp.allPhotosDir))
	copiedCount, err := pp.copyNewPhotos(photoFiles)
	if err != nil {
		return err
	}

	if len(successfulArchives) > 0 {
		if err := pp.moveArchivesToDone(successfulArchives); err != nil {
			pp.logMessage(fmt.Sprintf("Error moving archives: %v", err))
		}
	}

	// Print final ALL_PHOTOS details
	pp.logMessage("=== Final ALL_PHOTOS Directory Details ===")
	if err := pp.printAllPhotosDetails(); err != nil {
		return err
	}

	pp.logMessage("Processing complete!")
	pp.logMessage(fmt.Sprintf("Photos copied: %d", copiedCount))
	pp.logMessage(fmt.Sprintf("Photos skipped (duplicates): %d", len(photoFiles)-copiedCount))
	pp.logMessage("Session completed successfully")

	return nil
}

func (pp *PhotoProcessor) ProcessWithFlags(archiveDir string, archivePaths []string) error {
	pp.logSeparator()
	pp.logMessage("Google Photos Export Processor - Session Started")
	hashType := "MD5"
	pp.logMessage(fmt.Sprintf("Hash algorithm: %s", hashType))

	// Print initial ALL_PHOTOS details
	if err := pp.printAllPhotosDetails(); err != nil {
		return err
	}

	var archives []string
	var err error
	if len(archivePaths) > 0 {
		// Use provided archive paths
		archives = archivePaths
	} else {
		// Find archive files in the specified directory
		archives, err = pp.findArchiveFilesInDir(archiveDir)
		if err != nil {
			return err
		}
	}

	if len(archives) == 0 {
		pp.logMessage("No archive files found!")
		pp.logMessage("Supported formats: .zip, .tar.gz, .tgz, .tar")
		return nil
	}

	pp.logMessage(fmt.Sprintf("Found %d archive file(s)", len(archives)))
	for _, archive := range archives {
		pp.logMessage(fmt.Sprintf("  - %s", filepath.Base(archive)))
	}

	// Build the duplicate index once, before processing any archive.
	if err := pp.buildExistingPhotosIndex(); err != nil {
		return err
	}

	totalCopied := 0
	totalSkipped := 0

	// Process each archive in its own temp directory so identical relative
	// paths in different archives can never overwrite each other.
	for idx, archive := range archives {
		tempDir := filepath.Join(pp.scriptDir, fmt.Sprintf("temp_extraction_%d", idx))
		os.RemoveAll(tempDir)
		if err := os.MkdirAll(tempDir, 0755); err != nil {
			return err
		}

		if err := pp.extractArchive(archive, tempDir); err != nil {
			pp.logToConsole(fmt.Sprintf("Error extracting %s: %v", archive, err))
			os.RemoveAll(tempDir)
			continue
		}

		photoFiles, err := pp.findPhotoFiles(tempDir)
		if err != nil {
			os.RemoveAll(tempDir)
			return err
		}
		pp.logMessage(fmt.Sprintf("Found %d photo/video files in %s", len(photoFiles), filepath.Base(archive)))

		if len(photoFiles) > 0 {
			pp.logMessage(fmt.Sprintf("Copying new photos to %s...", pp.allPhotosDir))
			copied, err := pp.copyNewPhotos(photoFiles)
			if err != nil {
				os.RemoveAll(tempDir)
				return err
			}
			totalCopied += copied
			totalSkipped += len(photoFiles) - copied
		}

		if err := pp.moveArchivesToDone([]string{archive}); err != nil {
			pp.logMessage(fmt.Sprintf("Error moving archive: %v", err))
		}
		os.RemoveAll(tempDir)
	}

	pp.logMessage("=== Final ALL_PHOTOS Directory Details ===")
	if err := pp.printAllPhotosDetails(); err != nil {
		return err
	}

	pp.logMessage("Processing complete!")
	pp.logMessage(fmt.Sprintf("Photos copied: %d", totalCopied))
	pp.logMessage(fmt.Sprintf("Photos skipped (duplicates): %d", totalSkipped))
	pp.logMessage("Session completed successfully")

	return nil
}

// findArchiveFilesInDir finds supported archive files in a given directory
func (pp *PhotoProcessor) findArchiveFilesInDir(dir string) ([]string, error) {
	// Non-recursive on purpose: only the top level of the given directory is
	// scanned, so archives already moved into done/ are never re-processed.
	var archives []string
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := strings.ToLower(entry.Name())
		if strings.HasSuffix(name, ".zip") || strings.HasSuffix(name, ".tar.gz") || strings.HasSuffix(name, ".tgz") || strings.HasSuffix(name, ".tar") {
			archives = append(archives, filepath.Join(dir, entry.Name()))
		}
	}
	return archives, nil
}

func main() {
	var photosDir = flag.String("photos-dir", "ALL_PHOTOS", "Directory to store all photos")
	var archiveDir = flag.String("archive-dir", "inbox", "Directory to search for archives (default: ./inbox)")
	var archivePathsFlag = flag.String("archive-path", "", "Comma-separated list of archive file paths to process (overrides archive-dir if set)")
	flag.Parse()

	// Get current directory as script directory
	scriptDir, err := os.Getwd()
	if err != nil {
		fmt.Printf("Error getting current directory: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Script directory: %s\n", scriptDir)
	fmt.Printf("Photos directory: %s\n", filepath.Join(scriptDir, *photosDir))

	// Make sure the inbox exists so takeouts can simply be dropped in.
	inboxPath := *archiveDir
	if !filepath.IsAbs(inboxPath) {
		inboxPath = filepath.Join(scriptDir, inboxPath)
	}
	if err := os.MkdirAll(inboxPath, 0755); err != nil {
		fmt.Printf("Warning: could not create inbox %s: %v\n", inboxPath, err)
	}

	// Parse archive paths if provided
	var archivePaths []string
	if *archivePathsFlag != "" {
		for _, p := range strings.Split(*archivePathsFlag, ",") {
			trimmed := strings.TrimSpace(p)
			if trimmed != "" {
				archivePaths = append(archivePaths, trimmed)
			}
		}
	}

	processor, err := NewPhotoProcessor(scriptDir, *photosDir)
	if err != nil {
		fmt.Printf("Error creating processor: %v\n", err)
		os.Exit(1)
	}
	defer processor.Close()

	if err := processor.ProcessWithFlags(*archiveDir, archivePaths); err != nil {
		processor.logMessage(fmt.Sprintf("Error processing: %v", err))
		os.Exit(1)
	}
}
