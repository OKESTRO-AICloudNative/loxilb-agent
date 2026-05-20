#!/bin/bash
# Extract learnings from Ralph's progress.txt and update knowledge base
# Usage: ./scripts/extract_ralph_learnings.sh

set -e

RALPH_DIR="ralph"
TEMPLATES_DIR="templates"
PROGRESS_FILE="$RALPH_DIR/progress.txt"
EXTRACT_DIR="$RALPH_DIR/extracted_learnings"

echo "=== Ralph Learning Extraction Tool ==="
echo ""

# Check if progress.txt exists
if [ ! -f "$PROGRESS_FILE" ]; then
    echo "❌ Error: $PROGRESS_FILE not found"
    echo "Make sure Ralph has run at least once"
    exit 1
fi

# Create extraction directory
mkdir -p "$EXTRACT_DIR"

# Extract patterns
echo "📋 Extracting patterns..."
{
    echo "# Extracted Patterns - $(date +%Y-%m-%d)"
    echo ""
    grep -B 1 -A 5 "PATTERN:" "$PROGRESS_FILE" | sed '/^--$/d'
} > "$EXTRACT_DIR/patterns.md"
PATTERN_COUNT=$(grep -c "PATTERN:" "$PROGRESS_FILE" || echo "0")
echo "   Found $PATTERN_COUNT patterns → $EXTRACT_DIR/patterns.md"

# Extract gotchas
echo "🔧 Extracting gotchas/issues..."
{
    echo "# Extracted Gotchas - $(date +%Y-%m-%d)"
    echo ""
    grep -B 1 -A 5 "GOTCHA:" "$PROGRESS_FILE" | sed '/^--$/d'
} > "$EXTRACT_DIR/gotchas.md"
GOTCHA_COUNT=$(grep -c "GOTCHA:" "$PROGRESS_FILE" || echo "0")
echo "   Found $GOTCHA_COUNT gotchas → $EXTRACT_DIR/gotchas.md"

# Extract useful commands
echo "💻 Extracting useful commands..."
{
    echo "# Extracted Commands - $(date +%Y-%m-%d)"
    echo ""
    grep -B 1 -A 5 "USEFUL:" "$PROGRESS_FILE" | sed '/^--$/d'
} > "$EXTRACT_DIR/commands.md"
COMMAND_COUNT=$(grep -c "USEFUL:" "$PROGRESS_FILE" || echo "0")
echo "   Found $COMMAND_COUNT commands → $EXTRACT_DIR/commands.md"

# Extract performance measurements
echo "⚡ Extracting performance data..."
{
    echo "# Extracted Performance Data - $(date +%Y-%m-%d)"
    echo ""
    grep -B 1 -A 5 "PERFORMANCE:" "$PROGRESS_FILE" | sed '/^--$/d'
} > "$EXTRACT_DIR/performance.md"
PERF_COUNT=$(grep -c "PERFORMANCE:" "$PROGRESS_FILE" || echo "0")
echo "   Found $PERF_COUNT measurements → $EXTRACT_DIR/performance.md"

# Extract failures (for troubleshooting knowledge)
echo "🚨 Extracting failures and solutions..."
{
    echo "# Extracted Failures - $(date +%Y-%m-%d)"
    echo ""
    grep -B 5 -A 10 "FAILED\|ERROR\|ISSUE:" "$PROGRESS_FILE" | sed '/^--$/d'
} > "$EXTRACT_DIR/failures.md"
FAILURE_COUNT=$(grep -c "FAILED\|ERROR\|ISSUE:" "$PROGRESS_FILE" || echo "0")
echo "   Found $FAILURE_COUNT failure cases → $EXTRACT_DIR/failures.md"

# Extract discrepancies (docs vs reality)
echo "📝 Extracting documentation discrepancies..."
{
    echo "# Extracted Discrepancies - $(date +%Y-%m-%d)"
    echo ""
    grep -B 3 -A 5 "DISCREPANCY\|MISMATCH:" "$PROGRESS_FILE" | sed '/^--$/d'
} > "$EXTRACT_DIR/discrepancies.md"
DISCREP_COUNT=$(grep -c "DISCREPANCY\|MISMATCH:" "$PROGRESS_FILE" || echo "0")
echo "   Found $DISCREP_COUNT discrepancies → $EXTRACT_DIR/discrepancies.md"

# Generate summary report
{
    echo "# Learning Extraction Summary"
    echo "**Date**: $(date +%Y-%m-%d)"
    echo "**Progress file**: $PROGRESS_FILE"
    echo ""
    echo "## Extraction Results"
    echo ""
    echo "| Category | Count | Output File |"
    echo "|----------|-------|-------------|"
    echo "| Patterns | $PATTERN_COUNT | patterns.md |"
    echo "| Gotchas | $GOTCHA_COUNT | gotchas.md |"
    echo "| Commands | $COMMAND_COUNT | commands.md |"
    echo "| Performance | $PERF_COUNT | performance.md |"
    echo "| Failures | $FAILURE_COUNT | failures.md |"
    echo "| Discrepancies | $DISCREP_COUNT | discrepancies.md |"
    echo ""
    echo "## Next Steps"
    echo ""
    echo "1. Review extracted files in \`$EXTRACT_DIR/\`"
    echo "2. Categorize learnings:"
    echo "   - New eBPF patterns → \`templates/ebpf-patterns.md\`"
    echo "   - Common issues → \`templates/KNOWLEDGE-TROUBLESHOOTING-PATTERNS.md\`"
    echo "   - Build commands → \`templates/KNOWLEDGE-BUILD-SYSTEM.md\`"
    echo "   - Architecture insights → \`templates/KNOWLEDGE-SYSTEM-ARCHITECTURE.md\`"
    echo "3. Update relevant knowledge files"
    echo "4. Test with next PRPs generation"
    echo "5. Archive progress.txt:"
    echo "   \`mv $PROGRESS_FILE ${PROGRESS_FILE}.$(date +%Y%m%d)\`"
    echo ""
    echo "## Review Checklist"
    echo ""
    echo "- [ ] Review patterns.md - are they generalizable?"
    echo "- [ ] Review gotchas.md - should they prevent future issues?"
    echo "- [ ] Review commands.md - are they reusable?"
    echo "- [ ] Review performance.md - update targets if needed?"
    echo "- [ ] Review failures.md - document solutions?"
    echo "- [ ] Review discrepancies.md - update docs?"
} > "$EXTRACT_DIR/SUMMARY.md"

echo ""
echo "=== Extraction Summary ==="
echo "✓ Patterns: $PATTERN_COUNT"
echo "✓ Gotchas: $GOTCHA_COUNT"
echo "✓ Commands: $COMMAND_COUNT"
echo "✓ Performance: $PERF_COUNT"
echo "✓ Failures: $FAILURE_COUNT"
echo "✓ Discrepancies: $DISCREP_COUNT"
echo ""
echo "📁 All extractions saved to: $EXTRACT_DIR/"
echo "📋 Review summary: cat $EXTRACT_DIR/SUMMARY.md"
echo ""
echo "Next: Review and integrate learnings into templates/"
echo "      Then run: git add templates/ && git commit -m 'Update knowledge from Ralph'"
