# Darmem2

Darmem2 is a simple, yet high-performance, binary diffing and patching library, designed for applications requiring
efficient state delta transmission with minimal memory overhead.

> [!NOTE]
> Darmem2 is not locked into Karmem2, but it was created as a delta-compression over Karmem2 serialization format.

> [!WARNING]
> Darmem2 will use `unsafe` (and equivalent features if available in the targeting language) and might use
> assembly code for performance optimizations.

## Overview

This library calculates binary differences between two data sets and creates compact patch files optimized for:

- **Speed**: Take advantage of parallel processing to quickly compute differences.
- **Compact representation**: Generates compact patches that only include changed bytes, reducing bandwidth usage.
- **Fixed-Size Data**: Only works when both old and new states are of the same size (up to 2GB).
- **In-place binary patching**: Replaces at byte-level, better suited for scenarios where data is replaced without
  shifting or moving existing bytes.

## Languages

Darmem2 is available in multiple languages, including:

| Language | Generate              | Apply                 | Testing | Fuzzing | Maintainers | Implementer |
|----------|-----------------------|-----------------------|---------|---------|-------------|-------------|
| **Go**   | ✔️ <br/>Multi-thread  | ✔️ <br/>Single-thread | ✔️      | ✔️      | @inkeliz    | @inkeliz    |

## Is Darmem2 for you?

You need to meet the following requirements:

- Your data is binary and has a fixed size, it doesn't change size between old and new datasets.
- Your data is stable, meaning it doesn't move or shift existing bytes around.
- Your data is not pre-compressed or encrypted.
- Your data changes frequently (like 60 times per second).
- Your data-size is compatible with the memory-alignment requirements of the library.
- Your hardware can handle parallel processing (multiple CPU cores).
- Your concern is about generating patches quickly.

If you answered "yes" to all of the above, Darmem2 is likely a good fit for your use case. The use-case is likely very
specific, in our case, it is used in a game project where the game state uses Karmem2, a data-format that allows
multiple languages to read/write in a zero-copy way.

## Why Darmem2?

Darmem2 was created to be fast, instead of focusing on memory efficiency and patch compactness like other libraries. It
is currently used in a game project, computing diffs for each frame of the game state. Because games doesn't allocate
memory frequently, and moving data is already avoided, Darmem2 is the best choice for this scenario.

The algorithm is straightforward. It computes the difference between two binary data sets, grouping changes into lanes (
4 by default):

```
    OLD = [[1 2 3 4] [5 6 7 8] [9 1 2 3] [4 2 4 2]]
    NEW = [[1 2 3 4] [5 X Y Z] [9 1 2 W] [4 2 4 B]]
          -----------------------------------------
          [[       ] [  X Y Z] [      W] [      B]]
```

Then, we create a bit-mask for the lanes that have changed:

```
    OLD = [[1 2 3 4] [5 6 7 8] [9 1 2 3] [4 2 4 2]]
    NEW = [[1 2 3 4] [5 X Y Z] [9 1 2 W] [4 2 4 B]]
          -----------------------------------------
CHANGES = [[0 0 0 0] [0 1 1 1] [0 0 0 1] [0 0 0 1]]
```

Then, ignore non-changed data and append the new values to a respective table based on the changes:

```
    OLD = [[1 2 3 4] [5 6 7 8] [9 1 2 3] [4 2 4 2]]
    NEW = [[1 2 3 4] [5 X Y Z] [9 1 2 W] [4 2 4 B]]
          -----------------------------------------
CHANGES = [[0 0 0 0] [0 1 1 1] [0 0 0 1] [0 0 0 1]]

    LUT_DATA[ @as_uint4([0 1 1 1]) - 1] ++ [X, Y, Z]
    LUT_DATA[ @as_uint4([0 0 0 1]) - 1] ++ [W]
    LUT_DATA[ @as_uint4([0 0 0 1]) - 1] ++ [B]
```

The index is also stored in another array, with the respective table for each bit-mask:

```
    OLD = [[1 2 3 4] [5 6 7 8] [9 1 2 3] [4 2 4 2]]
    NEW = [[1 2 3 4] [5 X Y Z] [9 1 2 W] [4 2 4 B]]
          -----------------------------------------
CHANGES = [[0 0 0 0] [0 1 1 1] [0 0 0 1] [0 0 0 1]]

    LUT_POS[ @as_uint4([0 1 1 1]) - 1] ++ @as_uvarint(1)
    LUT_POS[ @as_uint4([0 0 0 1]) - 1] ++ @as_uvarint(2)
    LUT_POS[ @as_uint4([0 0 0 1]) - 1] ++ @as_uvarint(3 - 2)
```

That way, we can reconstruct the new state from the old state and the patch data. The patch is then serialized into a
custom binary format.

## Advantages

Darmem2 is faster than many other diffing libraries due to its design choices:

- **Single-pass diffing**: Computes differences in a single pass over the data
- **Parallel diffing**: Uses multiple threads to compute diffs concurrently
- **Avoids unnecessary allocations**: Reuses internal buffers between operations
- **Struct-Of-Arrays layout**: Optimizes the serialization and memory access patterns for better cache locality
- **In-place binary patching**: Efficiently applies patches without needing to shift or move existing data
- **Worker pooling**: Workers are reused across multiple diff operations

## Usage

```go
import "github.com/inkeliz/darmem2/darmem2go"

// Create a new diff
differ := darmem2.NewDiff(ConfigDiff{})

// Generate a patch - reusing an existing patch buffer if available
patch, err := differ.Generate(oldState, newState, existingPatchBuffer)
if err != nil {
// Handle error
}

// Create a new patcher instance
patcher := darmem2.NewPatcher()

// Later, apply the patch to update old state to new state
updatedState, err := patcher.Apply(oldState, patch)
if err != nil {
// Handle error
}
```

## Binary Patch Format

### Header (12 bytes)

- Byte 0: `'d'` (signature identifier)
- Byte 1: `0x01` (format version)
- Byte 2: Lanes bitmask `(1 << lanes) - 1`
- Byte 3: Reserved byte
- Bytes 4-7: Number of workers (fixed-uint32, little-endian)
- Bytes 8-11: Original data size (fixed-uint32, little-endian)

### Worker Segments

Each worker's data contains:

- Variable-length integer indicating segment size
- Multiple lane results (if segment size > 0)

### Lane Results

Each lane contains:

- Length of result data (variable-length integer)
- Changed bytes array (actual modified data)
- Index offsets array (list of variable-length integer, the positions where changes occur)

## License

See [LICENSE](LICENSE) file for details.
