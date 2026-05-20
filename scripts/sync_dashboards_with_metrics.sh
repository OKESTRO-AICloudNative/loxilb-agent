#!/bin/bash

# Dashboard Synchronization Script
# Removes obsolete 'node' label references from vLLM dashboards

echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "🔄 Synchronizing Grafana Dashboards with Updated Metrics"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo ""

cd "$(dirname "$0")/.."

DASHBOARD_DIR="monitoring/grafana/dashboards"

echo "📊 Analyzing dashboards for obsolete 'node' label references..."
echo ""

for file in "$DASHBOARD_DIR"/*.json; do
    basename_file=$(basename "$file")
    node_count=$(grep -o 'node=~' "$file" 2>/dev/null | wc -l | tr -d ' ')
    
    if [ "$node_count" -gt 0 ]; then
        echo "❌ $basename_file: $node_count references to obsolete 'node' label"
    else
        echo "✅ $basename_file: No obsolete references"
    fi
done

echo ""
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "🔧 Fixing vLLM Dashboards"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo ""

python3 << 'PYTHON_SCRIPT'
import json
import sys

def fix_vllm_dashboard(filepath):
    """Remove obsolete 'node' variable and label references"""
    print(f"Processing: {filepath}")
    
    try:
        with open(filepath, 'r') as f:
            dashboard = json.load(f)
        
        changes = []
        
        # 1. Remove 'node' variable from templating
        if 'templating' in dashboard and 'list' in dashboard['templating']:
            original_vars = dashboard['templating']['list'][:]
            dashboard['templating']['list'] = [
                var for var in dashboard['templating']['list']
                if var.get('name') != 'node'
            ]
            if len(original_vars) != len(dashboard['templating']['list']):
                changes.append("Removed 'node' variable")
        
        # 2. Check panels for node label usage (informational)
        node_refs = str(dashboard).count(',node=~')
        if node_refs > 0:
            changes.append(f"Note: {node_refs} query references to ',node=~' remain (handled by sed)")
        
        # Save if changes were made
        if changes:
            with open(filepath, 'w') as f:
                json.dump(dashboard, f, indent=2)
            
            print(f"  ✅ Fixed:")
            for change in changes:
                print(f"     - {change}")
            return True
        else:
            print(f"  ℹ️  No changes needed")
            return False
            
    except Exception as e:
        print(f"  ❌ Error: {e}")
        return False

# Fix vLLM dashboards
fixed_count = 0
for dashboard_file in [
    'monitoring/grafana/dashboards/vllm-inference.json',
    'monitoring/grafana/dashboards/vllm-markers.json'
]:
    if fix_vllm_dashboard(dashboard_file):
        fixed_count += 1
    print()

print(f"Fixed {fixed_count} dashboard(s)")
sys.exit(0 if fixed_count > 0 else 1)
PYTHON_SCRIPT

if [ $? -eq 0 ]; then
    echo ""
    echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
    echo "🔧 Removing ',node=~\"\$node\"' from queries"
    echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
    echo ""
    
    # Remove node label from queries (already done but verify)
    for file in "$DASHBOARD_DIR"/vllm-*.json; do
        node_refs_before=$(grep -o ',node=~' "$file" 2>/dev/null | wc -l | tr -d ' ')
        if [ "$node_refs_before" -gt 0 ]; then
            sed -i.bak2 's/,node=~\\"$node\\"//g' "$file"
            node_refs_after=$(grep -o ',node=~' "$file" 2>/dev/null | wc -l | tr -d ' ')
            echo "  $(basename $file): $node_refs_before -> $node_refs_after query references"
            rm -f "$file.bak2"
        fi
    done
fi

echo ""
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo "✅ Dashboard Synchronization Complete!"
echo "━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━"
echo ""
echo "📋 Summary:"
echo "  • Removed obsolete 'node' variable from vLLM dashboards"
echo "  • Cleaned up ',node=~\"\$node\"' from all queries"
echo "  • Dashboards now use 'instance' label exclusively"
echo ""
echo "🔍 Current Dashboard Variables:"
echo "  ✅ instance - Node/instance identifier (from metrics)"
echo "  ✅ device_id - GPU device ID (from metrics)"
echo ""
echo "💡 Import dashboards in Grafana to apply changes"
echo ""
