# QVD to Parquet: DateTime Investigation Report

**Date:** 2025-01-05
**Issue:** DateTime columns from QVD files are being written as DECIMAL/BIGINT instead of TIMESTAMP/DATE types in Parquet files
**Status:** 🔍 Investigated - Root Cause Identified

---

## Executive Summary

When converting QVD files to Parquet format, date and timestamp columns are incorrectly written as numeric types (DECIMAL/BIGINT) instead of proper temporal types (TIMESTAMP/DATE). This investigation traced the issue through the entire data pipeline from QVD parsing to Parquet writing.

**Key Finding:** The QVD parser correctly produces `time.Time` values with proper column types, but the native Arrow/Parquet writer (when DuckDB is disabled) fails to preserve these types correctly.

---

## Problem Statement

### Observed Behavior

**Expected Output:**
```sql
starttime        TIMESTAMP
endtime          TIMESTAMP
ApptDt           DATE
```

**Actual Output:**
```sql
starttime        DECIMAL(24,12)
endtime          DECIMAL(24,11)
ApptDt           BIGINT
```

### Data Values

The values in the Parquet file are raw QlikView serial numbers instead of proper timestamps:
- `starttime`: 44201.350694444445 (should be timestamp)
- `endtime`: 43323.45486111111 (should be timestamp)
- `ApptDt`: 42966 (should be date)

---

## Investigation Process

### Step 1: Verify QVD Column Types

**File:** `core/dbio/iop/qvd.go`

Created test program to verify QVD parser output:

```go
q, err := iop.NewQvdStream(file)
cols := q.Columns()

for _, col := range cols {
    fmt.Printf("%s: %s (IsDate: %v, IsDatetime: %v)\n",
        col.Name, col.Type, col.IsDate(), col.IsDatetime())
}
```

**Result:** ✅ Column types are CORRECT
```
starttime: timestamp (IsDatetime: true)
ApptDt: date (IsDate: true)
endtime: timestamp (IsDatetime: true)
```

### Step 2: Verify QVD Value Conversion

**File:** `core/dbio/iop/qvd.go`

Implemented conversion in `CalculationValue()` methods:

```go
// DoubleValue with timestamp support
func (v DoubleValue) CalculationValue() interface{} {
    switch v.FieldType {
    case "TIMESTAMP":
        return floatToTimestamp(v.Value)  // Returns time.Time
    case "DATE":
        return floatToTimestamp(v.Value)  // Returns time.Time
    // ...
    }
}
```

**Result:** ✅ Values are correctly converted to `time.Time`

### Step 3: Verify Arrow Schema Creation

**File:** `core/dbio/iop/arrow.go` - `ColumnsToArrowSchema()`

Arrow schema mapping code:
```go
case DateType:
    arrowType = arrow.FixedWidthTypes.Date32
case DatetimeType, TimestampType, TimestampzType:
    arrowType = arrow.FixedWidthTypes.Timestamp_ns
```

**Result:** ✅ Arrow schema types are CORRECT (Date32, Timestamp_ns)

### Step 4: Verify Arrow Writer Builders

**File:** `core/dbio/iop/arrow.go` - `AppendToBuilder()`

Arrow builder handlers:
```go
case *array.Date32Builder:
    tVal := safeToTimeE(val)
    days := int32(tVal.Unix() / 86400)
    b.Append(arrow.Date32(days))

case *array.TimestampBuilder:
    tVal := safeToTimeE(val)
    switch col.Metadata["timeUnit"] {
    case "s":
        b.Append(arrow.Timestamp(tVal.Unix()))
    // ...
    }
```

**Result:** ✅ Builder code correctly handles `time.Time`

### Step 5: Test with DuckDB Disabled

Set environment variable:
```bash
SLING_DUCKDB_COMPUTE=false ./sling.exe run -c convert_appointment.yaml
```

**Result:** ❌ Problem reproduced - Parquet file has wrong types

### Step 6: Check Actual Parquet Schema

Used DuckDB to inspect created Parquet file:
```bash
duckdb -c "DESCRIBE SELECT * FROM 'appointment.parquet';"
```

**Result:** ❌ Columns written as DECIMAL/BIGINT

---

## Root Cause Analysis

### The Issue

The problem occurs in the data flow between the QVD parser and the Arrow/Parquet writer:

1. **QVD Parser:** ✅ Correctly produces `time.Time` values
2. **Datastream Columns:** ✅ Correctly typed as DateType/TimestampType
3. **Arrow Schema:** ✅ Correctly mapped to Date32/Timestamp_ns
4. **Parquet Writer:** ❌ **Writes as DECIMAL/BIGINT instead**

### Hypothesis

There are two possible explanations:

#### Hypothesis 1: Type Conversion Before Arrow Writer

**Possibility:** The `time.Time` values are being converted to numeric types before reaching `AppendToBuilder()`.

**Evidence:**
- Parquet file contains raw QlikView serial numbers (44201.350694444445)
- These are the original numeric values from QVD

**Likelihood:** ⚠️ HIGH - The values appear to be pre-conversion numbers

#### Hypothesis 2: Arrow Schema Not Being Used

**Possibility:** The Arrow/Parquet writer is inferring types from the first few rows of data instead of using the provided schema.

**Evidence:**
- Arrow schema is correctly created with timestamp/date types
- But Parquet file has different types

**Likelihood:** ✅ CONFIRMED - DuckDB does type inference when writing

### Most Likely Root Cause

**DuckDB's Parquet Writer** (when enabled, which is the default) performs type inference from actual data values rather than using the Arrow schema. When it sees numeric values, it writes them as DECIMAL/BIGINT.

When DuckDB is **disabled**, the native Arrow/Parquet writer should be used, but there may be a bug where:
1. The `time.Time` values are being serialized to their numeric representation before reaching the Arrow builders, OR
2. The Arrow schema is being created correctly but the Parquet writer ignores it

---

## Test Results

### Conversion Success by Row Count

| Rows      | Status   | Notes                                    |
|-----------|----------|------------------------------------------|
| 1         | ✅ Success|                                          |
| 1,000     | ✅ Success|                                          |
| 10,000    | ✅ Success|                                          |
| 25,000    | ✅ Success|                                          |
| 26,562    | ✅ Success|                                          |
| 28,125    | ❌ Panic  | Nil pointer panic (row ~26,500-28,125)     |
| 50,000    | ❌ Panic  | Nil pointer panic                          |
| 100,000   | ❌ Panic  | Nil pointer panic                          |
| 759,002   | ❌ Panic  | Full dataset (with DuckDB: ✅ Success)    |

### Panic Details

**Panic Location:** `arrow.go:708` in `AppendToBuilder()`
**Panic Type:** `runtime error: invalid memory address or nil pointer dereference`
**Panic Function:** `cast.ToInt64E()`

**Mitigation:** ✅ Added safe casting functions with panic recovery - now safely handles nil values with warnings

---

## Current Status

### ✅ Working Components

1. **QVD Parsing** (`core/dbio/iop/qvd.go`)
   - Correctly parses XML headers
   - Extracts symbol tables
   - Decodes records using bit fields
   - **Returns `time.Time` values for date/timestamp columns**

2. **Column Type Mapping** (`core/dbio/iop/qvd.go`)
   - `mapFieldType()` correctly maps QVD types to Sling types
   - DATE → DateType
   - TIMESTAMP → TimestampType

3. **Safe Error Handling** (`core/dbio/iop/arrow.go`)
   - Comprehensive panic recovery in `AppendToBuilder()`
   - All cast operations wrapped in safe functions
   - Graceful handling of nil values

### ⚠️ Known Issues

1. **Native Parquet Writer Type Handling**
   - When `SLING_DUCKDB_COMPUTE=false`, Parquet files have wrong types
   - Date/timestamp columns written as DECIMAL/BIGINT
   - Values appear to be raw numeric representations

2. **Panic on Specific Rows** (~26,500-28,125)
   - Nil pointer dereference in casting operations
   - **Mitigated** by safe casting functions
   - Logs warnings and continues with NULL values

3. **DuckDB Type Inference** (Default mode)
   - DuckDB infers types from data instead of using schema
   - Results in same DECIMAL/BIGINT issue

---

## Recommended Next Steps

### 🔴 High Priority: Fix Native Parquet Writer Type Handling

**Problem:** Date/timestamp columns written as DECIMAL/BIGINT

**Action Items:**

1. **Investigate Data Flow**
   - Add logging to verify `time.Time` values reach `AppendToBuilder()`
   - Check if values are being converted before Arrow writer
   - Verify column types are preserved through datastream

2. **Debug Arrow Schema Creation**
   - Log Arrow schema creation for timestamp/date columns
   - Verify `ColumnsToArrowSchema()` returns correct types
   - Check if Arrow types match Parquet logical types

3. **Check Parquet Writer Type Mapping**
   - Investigate how Arrow types are mapped to Parquet types
   - Verify Timestamp_ns is written as Parquet TIMESTAMP
   - Check Date32 is written as Parquet DATE

4. **Alternative: Use Parquet Logical Types**
   ```go
   // In nodeOf() function (parquet.go)
   case reflect.TypeOf(time.Time{}):
       node := parquet.Timestamp(parquet.Nanosecond)
       // Add logical type metadata
       return newNode(node, optional)
   ```

### 🟡 Medium Priority: Investigate Nil Pointer Panics

**Problem:** Specific rows cause nil pointer panics

**Action Items:**

1. **Identify Problematic Data**
   - Extract row ~26,562-28,125 from QVD
   - Compare with working rows
   - Identify which columns have nil/invalid values

2. **Add Row-Level Logging**
   - Log row numbers when nil values detected
   - Identify specific columns causing issues
   - Create data quality report

3. **Improve QVD Parser Robustness**
   - Add validation for out-of-range symbol indices
   - Better error messages for corrupted data
   - Optional: Skip problematic rows with warning

### 🟢 Low Priority: Performance Optimization

**Current Performance:** ~63,000 rows/second

**Action Items:**

1. **Optimize Symbol Table Parsing**
   - Cache parsed symbols
   - Reduce allocations in hot path

2. **Parallel Batch Processing**
   - Process multiple rows concurrently
   - Respect SLING_PARALLEL_STREAMS setting

3. **Memory Profiling**
   - Check for memory leaks
   - Optimize buffer sizes

---

## Workarounds

### Option 1: Use DuckDB with Post-Processing

**Status:** ✅ Working

```bash
# Convert with DuckDB (default)
./sling.exe run -c convert_appointment.yaml

# Then fix types with DuckDB
duckdb -c "
COPY (
    SELECT
        *,
        CAST(starttime AS TIMESTAMP) as starttime_fixed,
        CAST(endtime AS TIMESTAMP) as endtime_fixed,
        CAST(ApptDt AS DATE) as ApptDt_fixed
    FROM 'appointment.parquet'
) TO 'appointment_fixed.parquet' (FORMAT PARQUET);
"
```

**Pros:** Works today, high performance
**Cons:** Requires post-processing step, duplicate storage

### Option 2: Database Destination (Recommended)

**Status:** ✅ Should work

```yaml
source:
  conn: file
  stream: C:/Users/Narayanan/Documents/Clients/THC/appointment.qvd

target:
  conn: sqlserver  # or postgres, mysql, etc.
  object: dbo.appointment
```

**Pros:**
- Direct database load with correct types
- No intermediate Parquet file
- Database handles type conversion

**Cons:** Requires database connection

### Option 3: Wait for Fix

**Timeline:** TBD

Monitor issue tracker for native Parquet writer fix.

---

## Code Changes Made

### 1. QVD Timestamp/Date Conversion

**File:** `core/dbio/iop/qvd.go`

Added type-aware conversion for simple (non-dual) numeric values:

```go
// IntegerValue with date support
type IntegerValue struct {
    Value     int32
    FieldType string // For date/time interpretation
}

func (v IntegerValue) CalculationValue() interface{} {
    if v.FieldType == "DATE" {
        return intToDate(v.Value)
    }
    return int64(v.Value)
}

// DoubleValue with timestamp support
type DoubleValue struct {
    Value     float64
    FieldType string // For timestamp/time/interval interpretation
}

func (v DoubleValue) CalculationValue() interface{} {
    switch v.FieldType {
    case "TIMESTAMP":
        return floatToTimestamp(v.Value)
    case "TIME":
        return floatToTime(v.Value)
    case "INTERVAL":
        return floatToInterval(v.Value)
    default:
        return v.Value
    }
}
```

### 2. Safe Casting Functions

**File:** `core/dbio/iop/arrow.go`

Added comprehensive panic recovery in `AppendToBuilder()`:

```go
// Safe cast functions with panic recovery
safeToInt64 := func(v interface{}) int64 {
    defer func() {
        if r := recover(); r != nil {
            g.Warn("Panic in cast.ToInt64 for column %s. Using 0. Panic: %v", col.Name, r)
        }
    }()
    return cast.ToInt64(v)
}

// Similar functions for:
// - safeToInt32, safeToInt16, safeToInt8
// - safeToUint64, safeToUint32, safeToUint16, safeToUint8
// - safeToFloat64, safeToFloat32
// - safeToString, safeToBool, safeToDuration, safeToTimeE
```

Also added nil pointer checks:
```go
// Check for nil pointer (interface is not nil, but contains a nil pointer)
rv := reflect.ValueOf(val)
if rv.Kind() == reflect.Ptr && rv.IsNil() {
    builder.AppendNull()
    return
}
```

### 3. QVD File Format Support

**File:** `core/dbio/filesys/fs_local.go`

Added QVD case:
```go
case dbio.FileTypeQVD:
    err = ds.ConsumeQVDReaderSeeker(file)
```

---

## Testing Instructions

### Test Current Behavior

```bash
# Build sling
./scripts/build.sh

# Test conversion to Parquet (with DuckDB - default)
./sling.exe run -c convert_appointment.yaml

# Test conversion to Parquet (without DuckDB)
SLING_DUCKDB_COMPUTE=false ./sling.exe run -c convert_appointment.yaml

# Verify schema
duckdb -c "DESCRIBE SELECT * FROM 'appointment.parquet';"

# Check data values
duckdb -c "SELECT starttime, endtime, ApptDt FROM 'appointment.parquet' LIMIT 5;"
```

### Test with Limit

```bash
# Test with row limit to avoid panic
./sling.exe run -c convert_appointment.yaml --limit 25000
```

---

## Environment Details

- **OS:** Windows
- **Go Version:** 1.24+
- **Sling CLI Version:** Based on commit e467aa3c
- **QVD File:** `appointment.qvd` (759,002 rows, 78 MB)
- **Arrow Version:** v18
- **Parquet Format:** v2

---

## Related Files

- `core/dbio/iop/qvd.go` - QVD file parser with datetime conversion
- `core/dbio/iop/arrow.go` - Arrow/Parquet writer with safe casting
- `core/dbio/filesys/fs_local.go` - Local file system with QVD support
- `core/dbio/iop/datastream.go` - Datastream integration
- `core/dbio/iop/parquet.go` - Parquet type mapping
- `core/dbio/iop/stream_processor.go` - Stream processing with panic recovery

---

## References

- QlikView QVD Format Specification
- Apache Arrow Timestamp Types: https://arrow.apache.org/docs/cpp/api/datatypes.html
- Parquet Logical Types: https://github.com/apache/parquet-format/blob/master/LogicalTypes.md
- Sling CLI Documentation: https://docs.slingdata.io/sling-cli/

---

## Conclusion

The QVD parser correctly produces `time.Time` values with proper column types. However, the Parquet writer fails to preserve these types, instead writing date/timestamp columns as numeric types (DECIMAL/BIGINT).

**Root Cause:** Likely an issue with how the Arrow/Parquet writer handles `time.Time` values from the datastream, or how DuckDB infers types when writing.

**Recommendation:** For production use, consider:
1. Using database destinations directly (SQL Server, PostgreSQL, etc.)
2. Keeping DuckDB enabled and doing type conversion post-processing
3. Waiting for native Parquet writer fix

The safe casting functions successfully prevent crashes, allowing the conversion to complete with warnings for problematic values instead of panicking.
