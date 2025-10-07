# Darmem2 Go

A fast binary diffing and patching library implemented in Go.

## Overview

Darmem2 Go is a Go implementation of the Darmem2 binary diffing algorithm.

## Installation

```bash
go get github.com/inkeliz/darmem2
```

## Usage

### Creating a Binary Diff

```go
import "github.com/inkeliz/darmem2/darmem2go"

func main() {
    // Create a new diff instance with default options
    diff := darmem2.NewDiff(darmem2.ConfigDiff{
        Lanes:   4,      // Number of lanes to use for diffing
        Workers: 8,      // Number of worker goroutines to use
    })
    
    // Generate a patch between old and new data
    oldData := []byte{...}  // Your original data (MUST be size-aligned)
    newData := []byte{...}  // Your modified data (MUST be the same length as oldData)
    
    patch, err := diff.Generate(oldData, newData, nil)
    if err != nil {
        // Handle error
    }
    
    // Save or use the patch...
}
```

### Applying a Patch

```go
import "github.com/yourusername/darmem2"

func main() {
	
	patcher := darmem2.NewPatcher()
	
    // Apply a patch to old data to get new data
    oldData := []byte{...}  // Your original data
    patch := []byte{...}    // The patch generated earlier
    
	// The oldData will be modified to construct newData
    newData, err := patcher.Apply(oldData, patch)
    if err != nil {
        // Handle error
    }
    
    // Use the reconstructed newData...
}
```

## API Documentation

### `NewDiff(ConfigDiff{}) *Diff`

Creates a new diff instance, with default configuration or custom options.

### `Diff.Generate(old, new, patch []byte) ([]byte, error)`

Generates a binary patch between `old` and `new` data. If `patch` is provided, it will be reused if possible.

### `NewPatcher() *Patcher`

Creates a new patcher instance for applying patches to data.

### `Patcher.Apply(old, patch []byte) (new []byte, err error)`

Applies a patch to the original data to produce the new data.