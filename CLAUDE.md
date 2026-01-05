# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project Overview

Sling CLI is a data integration tool built in Go that enables Extract & Load (EL) data pipelines between databases, file systems, and APIs. It's distributed as a single binary and supports 40+ databases, multiple file systems (S3, Azure, GCS, SFTP, etc.), and various file formats (CSV, Parquet, JSON, Avro, Excel, etc.).

## Build Commands

### Standard Build
```bash
# Build the sling binary
./scripts/build.sh

# On Windows (PowerShell)
.\scripts\build.ps1
```

The build script handles go.mod cleanup and produces the `sling` binary in the root directory.

### Build for Testing
```bash
# Build with test configurations
./scripts/build.test.sh
```

## Running Tests

### Full Test Suite
```bash
./scripts/test.sh
```

**Note**: The full test suite requires numerous database and file system connections defined as shown in `cmd/sling/sling_test.go:52-83`. It's recommended to target specific tests instead.

### Targeting Specific Tests

**Database Suite**:
```bash
cd cmd/sling
go test -v -run TestSuiteDatabasePostgres              # all Postgres tests
go test -v -run TestSuiteDatabasePostgres -- 1-3       # tests 1, 2, 3
go test -v -run TestSuiteDatabaseMysql                 # all MySQL tests
```

**File Suite**:
```bash
cd cmd/sling
go test -v -run TestSuiteFileS3                        # all S3 tests
go test -v -run TestSuiteFileS3 -- 1,2,3               # tests 1, 2, 3
go test -v -run TestSuiteFileLocal -- 5+               # test 5 and after
```

**CLI Suite**:
```bash
cd cmd/sling
export SLING_BIN=./sling
go test -v -run TestCLI                                # all CLI tests
go test -v -run TestCLI -- 31+                         # test 31 onwards
go test -v -run TestCLI -- "1,2,3"                     # tests 1, 2, 3
```

**Core Tests**:
```bash
cd core/sling
go test -v -run TestReplication
go test -v -run TestTransformMsUUID
go test -v -run TestColumnCasing
```

### Test Configuration Files

- Database suite: `cmd/sling/tests/suite.db.template.tsv`
- File suite: `cmd/sling/tests/suite.file.template.tsv`
- CLI suite: `cmd/sling/tests/suite.cli.yaml`
- Replication test files: `cmd/sling/tests/replications/*.yaml`
- Test data files: `cmd/sling/tests/files/*`

### Adding New Tests

When adding features or fixing bugs, add tests primarily to the CLI suite at `cmd/sling/tests/suite.cli.yaml`. The database and file suites are templates that apply across all connectors and should only be modified internally.

For new CLI test entries:
- Create replication files in `cmd/sling/tests/replications/` if needed
- Add source files to `cmd/sling/tests/files/` if needed
- Include expected output or row counts in the test entry

## High-Level Architecture

### Directory Structure

- **cmd/sling/** - CLI entry point and command handlers (`sling_run.go`, `sling_conns.go`, `sling_cloud.go`, etc.)
- **core/sling/** - Business logic for task execution, replications, and pipelines
- **core/dbio/** - I/O abstraction layer for databases and file systems
  - **database/** - Database connection implementations (40+ connectors)
  - **filesys/** - File system implementations (S3, Azure, GCS, SFTP, local, etc.)
  - **iop/** - Data interchange layer (Dataflow, Datastream, Dataset)
  - **api/** - REST API source support
  - **connection/** - Universal connection abstraction
- **api/** - API spec definitions for REST API sources

### Core Execution Model

The architecture follows a three-layer data flow:

1. **Connection Layer** (`connection/connection.go`)
   - Universal `Connection` struct representing any source/target
   - Converts to specific types: `AsDatabase()`, `AsFile()`, or `AsAPI()`

2. **Storage Layer** (`database/` and `filesys/`)
   - **Database Interface**: Common interface for all databases with methods for query, metadata, bulk operations
   - **FileSysClient Interface**: Common interface for file systems with CRUD operations and format handling
   - Each storage type implements full CRUD, schema introspection, and bulk export/import

3. **Data Interchange Layer** (`iop/`)
   - **Dataflow**: Collection of concurrent datastreams with column metadata
   - **Datastream**: Stream of rows with schema and type information
   - **Dataset**: In-memory collected data
   - Handles format conversions, transformations, buffering, and concurrent processing

### Task Execution Flow

```
CLI Input → Config Creation → TaskExecution Setup
    ↓
Determine JobType (DbToDb, FileToDB, DbToFile, FileToFile, ApiToDB, etc.)
    ↓
Execute() Method orchestrates:
    - Pre-hooks
    - Source connection & read operation
    - Dataflow creation with transforms
    - Target connection & write operation
    - Post-hooks
    ↓
Status Tracking & Reporting
```

**Key structs**:
- `Config` (in `core/sling/config.go`) - Describes the data transfer specification
- `TaskExecution` (in `core/sling/task_exec.go`) - Holds execution state and orchestrates the transfer
- Different run methods: `runDbToDb()`, `runFileToDB()`, `runDbToFile()`, etc. in `core/sling/task_run.go`

### Load Modes

Sling supports multiple load strategies:

1. **full-refresh** - Drop/create table and reload all data
2. **truncate** - Keep structure, clear data, reload
3. **incremental** - Merge new/updated rows based on update_key and primary_key
4. **snapshot** - Point-in-time snapshot with timestamp tracking
5. **backfill** - Reload historical ranges based on partition column

Each mode has specific logic for creating temporary tables, generating merge/upsert SQL, and tracking state.

### Replication System

The replication system (`core/sling/replication.go`) enables batch processing of multiple streams:

- **ReplicationConfig** - YAML/JSON definition with defaults and stream-level overrides
- **Compile()** - Converts to individual `Config` objects for each stream
- **ReplicationState** - Tracks execution across all streams, maintains incremental state
- **Hooks** - Pre/post/error execution handlers for setup/cleanup

Replications support:
- Wildcard stream selection (e.g., `my_schema.*`)
- Per-stream configuration overrides
- Incremental state tracking
- Parallel execution of streams

### Database Plugin Pattern

Each database type extends `BaseConn` (in `core/dbio/database/database.go`) with specialized:
- Connection string formatting
- DDL generation (CREATE TABLE, indexes, etc.)
- Type mapping and casting
- Bulk export/import optimizations
- Dialect-specific SQL features

### File System Plugin Pattern

Each file system client extends `BaseFileSysClient` with specialized:
- Authentication and connection handling
- Path manipulation and listing
- Format detection (CSV, Parquet, JSON, etc.)
- Streaming read/write operations
- Concurrent download/upload capabilities

### Concurrency Model

- **Dataflow level**: Multiple datastreams process in parallel
- **Datastream level**: Rows batched and processed concurrently
- **File system level**: Configurable parallelism (defaults to CPU count)
- **Database level**: Batch inserts with configurable batch size
- **Background goroutines**: Progress tracking, heartbeat, state persistence

## Important Patterns

### go.mod Replace Directives

The project uses local replace directives for development:
```
replace github.com/flarco/g => ../g
replace github.com/slingdata-io/sling => ../sling
```

The build scripts automatically handle these during builds. If you need to modify dependencies, ensure these replacements are properly managed.

### Testing Connection Requirements

Database and file tests require environment variables or connection configurations. See `cmd/sling/sling_test.go` for the full list of required connections (POSTGRES, MYSQL, SNOWFLAKE, AWS_S3, etc.).

For local development, you can set up connections using:
```bash
sling conns set MY_PG url='postgresql://postgres:password@localhost:5432/postgres'
sling conns list
```

### Error Handling

- Use Go contexts for cancellation and timeouts
- Collect errors from concurrent operations using error groups
- Provide context-rich error messages that include connection names and operation details

### Adding a New Database Connector

1. Create a new file in `core/dbio/database/database_<name>.go`
2. Implement the `Connection` interface methods
3. Add type mapping in `GetNativeType()` and `GetColumnType()`
4. Implement bulk operations: `BulkImportStream()`, `BulkExportStream()`
5. Add DDL generation in `GenerateDDL()`
6. Register the connector type in the connection factory

### Adding a New File System

1. Create a new file in `core/dbio/filesys/fs_<name>.go`
2. Implement the `FileSysClient` interface methods
3. Handle authentication and connection setup in `Init()`
4. Implement `List()`, `ReadDataflow()`, `WriteDataflow()`
5. Register the file system type in the factory

## Key Configuration Files

- `.sling/env.yaml` - Local connection storage (created by `sling conns` commands)
- Replication configs - YAML/JSON with `source`, `target`, `defaults`, and `streams`
- Pipeline configs - YAML with `steps` array for multi-step workflows

## Branch Naming Convention

- `feature/your-feature-name` - New features
- `bugfix/issue-description` - Bug fixes
- `docs/update-description` - Documentation updates

## Parallel Execution

### Parallel Replication Streams

Sling supports parallel execution of replication streams to improve performance. This feature is controlled by environment variables:

**Environment Variables:**
- `SLING_PARALLEL_STREAMS=N` - Set number of concurrent streams (default: 1, sequential)
  - `SLING_PARALLEL_STREAMS=4` - Run up to 4 streams in parallel
  - `SLING_PARALLEL_STREAMS=-1` - Auto-detect based on CPU cores (max 8)
- `SLING_DISABLE_PARALLEL=true` - Explicitly disable parallel execution
- `SLING_CONCURRENT_IMPORTS=true` - Enable concurrent datastream imports within a task (experimental)

**Features:**
- Dependency resolution: Streams with `depends_on` wait for dependencies to complete
- Schema safety: Pre-creates all schemas before parallel execution
- Table-level locking: Prevents race conditions for full-refresh/truncate on same table
- Connection failure handling: Stops all streams if connection fails
- Progress tracking: Real-time status for each parallel stream

**Example:**
```bash
# Run replication with 4 parallel streams
SLING_PARALLEL_STREAMS=4 sling run -r replication.yaml

# Auto-detect parallelism based on CPU
SLING_PARALLEL_STREAMS=-1 sling run -r replication.yaml
```

**Important Notes:**
- Parallel execution is disabled by default for safety
- Each stream uses its own temp table, so parallel writes to the same final table are safe
- Connection pooling limits may affect maximum parallelism
- Monitor memory usage when running many streams in parallel

### Implementation Details

Parallel execution is implemented in `cmd/sling/sling_run_parallel.go` with:
- Dependency DAG resolution
- Sync.Map for tracking completed/failed streams
- Table-level mutexes for chunk load operations
- Schema pre-creation to avoid race conditions
- Semaphore pattern to limit concurrency

## Development Notes

- Go version: 1.24+ required
- C compiler required for CGO dependencies (gcc, tdm-gcc, or mingw)
- The CLI uses `github.com/integrii/flaggy` for flag parsing
- Progress tracking uses `gopkg.in/cheggaaa/pb.v2`
- Database connections use context-based lifecycle management
- All data operations stream through channels to support large datasets
- Parallel execution uses goroutines with careful synchronization for schema/table operations
