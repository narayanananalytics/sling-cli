# QVD to Parquet Conversion with Sling

Complete guide for converting QlikView Data (QVD) files to Parquet format using Sling CLI without database connections.

## Table of Contents
- [Basic Conversion](#basic-conversion)
- [Wildcard Patterns](#wildcard-patterns)
- [Cloud Storage](#cloud-storage)
- [Configuration Options](#configuration-options)
- [Schema Handling](#schema-handling)
- [Performance Tuning](#performance-tuning)

---

## Basic Conversion

### Single File Conversion

**Command Line:**
```bash
# Using file:// prefix
sling run \
  --src-stream file:///path/to/data.qvd \
  --tgt-object file:///path/to/output.parquet

# Auto-detected (simpler)
sling run \
  --src-stream ./data.qvd \
  --tgt-object ./output.parquet
```

**YAML Config (Recommended):**

Create `convert.yaml`:
```yaml
source:
  stream: file:///path/to/input.qvd

target:
  object: file:///path/to/output.parquet
```

Run:
```bash
sling run -c convert.yaml
```

---

## Wildcard Patterns

### Multiple QVD Files → Single Parquet

```bash
# All QVD files in directory
sling run \
  --src-stream "./data/sales_*.qvd" \
  --tgt-object "./output/sales_combined.parquet"

# Pattern matching
sling run \
  --src-stream "./data/sales_202[0-9].qvd" \
  --tgt-object "./output/sales_decade.parquet"

# Recursive (all subdirectories)
sling run \
  --src-stream "./data/**/*.qvd" \
  --tgt-object "./output/all_data.parquet"
```

**YAML Config:**
```yaml
source:
  stream: ./data/*.qvd

target:
  object: ./output/combined.parquet
```

---

## Cloud Storage

### S3 (Amazon S3)

**Setup:**
```bash
export AWS_ACCESS_KEY_ID=your_access_key
export AWS_SECRET_ACCESS_KEY=your_secret_key
```

**Conversion:**
```bash
# S3 to S3
sling run \
  --src-stream s3://input-bucket/qvd-files/data.qvd \
  --tgt-object s3://output-bucket/parquet/data.parquet

# S3 wildcard to S3
sling run \
  --src-stream s3://input-bucket/qvd-files/*.qvd \
  --tgt-object s3://output-bucket/parquet/combined.parquet

# Local to S3
sling run \
  --src-stream ./data.qvd \
  --tgt-object s3://my-bucket/data.parquet

# S3 to Local
sling run \
  --src-stream s3://my-bucket/data.qvd \
  --tgt-object ./data.parquet
```

### Azure Blob Storage

**Setup:**
```bash
export AZURE_STORAGE_ACCOUNT=your_account
export AZURE_STORAGE_KEY=your_key
```

**Conversion:**
```bash
# Azure to Azure
sling run \
  --src-stream azure://input-container/data.qvd \
  --tgt-object azure://output-container/data.parquet

# Local to Azure
sling run \
  --src-stream ./data.qvd \
  --tgt-object azure://my-container/data.parquet
```

### Google Cloud Storage

**Setup:**
```bash
export GOOGLE_APPLICATION_CREDENTIALS=/path/to/service-account.json
```

**Conversion:**
```bash
# GCS to GCS
sling run \
  --src-stream gs://input-bucket/data.qvd \
  --tgt-object gs://output-bucket/data.parquet

# GCS to Local
sling run \
  --src-stream gs://my-bucket/data.qvd \
  --tgt-object ./data.parquet
```

---

## Configuration Options

### Column Selection

**Command Line:**
```bash
sling run \
  --src-stream ./data.qvd \
  --select id,name,amount,date \
  --tgt-object ./output.parquet
```

**YAML:**
```yaml
source:
  stream: ./data.qvd
  select: [id, name, amount, date]
  # or exclude columns
  select: [id, name, -internal_field]

target:
  object: ./output.parquet
```

### Compression

```yaml
source:
  stream: ./data.qvd

target:
  object: ./output.parquet
  options:
    compression: snappy    # Options: snappy, gzip, none
```

**Command Line:**
```bash
sling run \
  --src-stream ./data.qvd \
  --tgt-object ./output.parquet \
  --tgt-options '{"compression": "gzip"}'
```

### Parquet-Specific Options

```yaml
source:
  stream: ./data.qvd

target:
  object: ./output.parquet
  options:
    compression: snappy
    row_group_size: 1000000     # Parquet row group size
    batch_size: 10000            # Batch insert size
    file_size: 500000000         # Max file size in bytes (for splitting)
```

---

## Schema Handling

### Different Schemas in Multiple QVD Files

When reading multiple QVD files with different XML headers:

**File 1:** `[id, name, date]`
**File 2:** `[id, name, amount]`
**File 3:** `[id, name, status]`

**Result:** Merged schema → `[id, name, date, amount, status]`

- Files with missing columns get `NULL` values
- Column matching is by **name**, not position
- Type conflicts are resolved automatically

### Schema Merging Behavior

| Scenario | Behavior |
|----------|----------|
| New columns added | Added to schema with `NULL` for existing files |
| Different column order | Matched by name, order doesn't matter |
| Type conflicts | Sling attempts to cast to common type |
| Missing columns | Filled with `NULL` values |

### Monitoring Schema Merges

```bash
# Run with debug to see schema changes
sling run \
  --src-stream "./data/*.qvd" \
  --tgt-object "./output/combined.parquet" \
  --debug
```

Output example:
```
[DEBUG] file1.qvd => [integer, text, date]
[DEBUG] file2.qvd => [integer, text, decimal]
[WARN] columns merged, types evolved
```

---

## Performance Tuning

### For Large Files

```yaml
source:
  stream: ./large_data.qvd

target:
  object: ./output.parquet
  options:
    compression: snappy           # Faster than gzip
    row_group_size: 1000000       # Larger groups = better compression
    batch_size: 10000             # Process in batches
```

### Parallel Processing

```bash
# Set concurrency (default: CPU count)
export CONCURRENCY_LIMIT=8

sling run \
  --src-stream "./data/*.qvd" \
  --tgt-object "./output/combined.parquet"
```

### Memory Management

```bash
# Limit rows (for testing)
sling run \
  --src-stream ./data.qvd \
  --tgt-object ./output.parquet \
  --limit 10000

# Skip rows (for testing)
sling run \
  --src-stream ./data.qvd \
  --tgt-object ./output.parquet \
  --offset 1000 \
  --limit 100
```

---

## Complete Examples

### Example 1: Basic Conversion with Column Selection

**convert_basic.yaml:**
```yaml
source:
  stream: ./sales_data.qvd
  select: [transaction_id, customer_id, amount, transaction_date]

target:
  object: ./sales_data.parquet
  options:
    compression: snappy
```

```bash
sling run -c convert_basic.yaml
```

### Example 2: Wildcard Pattern with Custom Options

**convert_wildcard.yaml:**
```yaml
source:
  stream: s3://my-bucket/sales/sales_202*.qvd
  select: [id, customer, amount, date]

target:
  object: s3://my-bucket/parquet/sales_2020s.parquet
  options:
    compression: gzip
    row_group_size: 500000
```

```bash
export AWS_ACCESS_KEY_ID=your_key
export AWS_SECRET_ACCESS_KEY=your_secret
sling run -c convert_wildcard.yaml
```

### Example 3: Multiple Directories

**convert_multiple.yaml:**
```yaml
# Convert all QVD files from multiple directories
source:
  stream: ./data/2023/*.qvd

target:
  object: ./output/2023_combined.parquet
  options:
    compression: snappy
    file_size: 1000000000    # Split into 1GB files
```

### Example 4: Schema Evolution Handling

When files have evolved schemas:

```bash
# Monitor the merge process
sling run \
  --src-stream "./data/historical_*.qvd" \
  --tgt-object "./output/full_history.parquet" \
  --debug
```

---

## Troubleshooting

### Check File Detection

```bash
# Test if files are found
sling run \
  --src-stream "./data/*.qvd" \
  --tgt-object ./test.parquet \
  --debug
```

Look for:
```
[DEBUG] listing path: ./data/
[TRACE] found 5 matching files
```

### Schema Conflicts

If you see type conflict warnings:
```bash
[WARN] column 'amount' type changed from integer to decimal
```

**Solution:** Explicitly specify column types:
```yaml
source:
  stream: ./data.qvd
  columns:
    amount: decimal

target:
  object: ./output.parquet
```

### Memory Issues

For very large files:
```yaml
target:
  object: ./output.parquet
  options:
    row_group_size: 100000      # Smaller groups
    batch_size: 1000             # Smaller batches
    file_size: 100000000         # Split into 100MB files
```

---

## Best Practices

1. **Use YAML configs** for reproducibility
2. **Test with `--limit`** first to verify schema
3. **Use `--debug`** when troubleshooting
4. **Set appropriate compression** based on use case:
   - `snappy` - Faster compression, good for query performance
   - `gzip` - Better compression, slower
5. **Monitor schema changes** when processing wildcards
6. **Use cloud-native paths** (s3://, gs://, azure://) for cloud-to-cloud

---

## Quick Reference

| Task | Command |
|------|---------|
| Single file | `sling run --src-stream ./data.qvd --tgt-object ./data.parquet` |
| Wildcard | `sling run --src-stream "./data/*.qvd" --tgt-object ./combined.parquet` |
| With columns | `sling run --src-stream ./data.qvd --select id,name --tgt-object ./out.parquet` |
| Compressed | `sling run --src-stream ./data.qvd --tgt-object ./out.parquet --tgt-options '{"compression":"gzip"}'` |
| S3 to S3 | `sling run --src-stream s3://bucket/in.qvd --tgt-object s3://bucket/out.parquet` |
| Debug mode | `sling run --src-stream ./data.qvd --tgt-object ./out.parquet --debug` |

---

## Additional Resources

- **Sling Documentation:** https://docs.slingdata.io/sling-cli/
- **QVD File Format:** See `PyQvd/docs/source/guide/qvd-file-format.rst`
- **Help:** `sling run --help`
- **Examples:** `sling run --examples`
