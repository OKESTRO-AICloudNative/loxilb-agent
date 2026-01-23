#!/bin/bash

# Quick L4 Tracing Test Script
# Tests basic L4 tracing functionality with loxicmd for TCP/SCTP/UDP

set -e

LOXICMD="${LOXICMD:-/usr/local/sbin/loxicmd}"

echo "=================================="
echo "L4 Trace Quick Test (TCP/SCTP/UDP)"
echo "=================================="
echo "loxicmd:    $LOXICMD"
echo ""

echo "1️⃣  Checking initial L4 trace status..."
$LOXICMD get l4trace || echo "Not configured yet"
echo ""

echo "2️⃣  Enabling L4 tracing with 100% sampling..."
$LOXICMD create l4trace --sampling 100
echo ""

echo "3️⃣  Verifying L4 trace is enabled..."
$LOXICMD get l4trace
echo ""

echo "4️⃣  Waiting 5 seconds for traffic to be traced..."
echo "   (Generate some TCP/UDP/SCTP traffic to see stats)"
sleep 5

echo "5️⃣  Checking statistics after traffic..."
$LOXICMD get l4trace
echo ""

echo "6️⃣  Setting sampling rate to 50%..."
$LOXICMD set l4trace-sampling --rate 50
echo ""

echo "7️⃣  Verifying new sampling rate..."
$LOXICMD get l4trace
echo ""

echo "8️⃣  Resetting statistics..."
$LOXICMD reset l4trace-stats
echo ""

echo "9️⃣  Verifying stats were reset..."
$LOXICMD get l4trace
echo ""

echo "🔟  Disabling L4 tracing..."
$LOXICMD delete l4trace
echo ""

echo "✅ L4 Trace quick test completed!"
echo ""
echo "📊 To see actual traces:"
echo "  1. Jaeger UI: http://localhost:16686"
echo "  2. loxilb logs: /var/log/loxilb.log or docker logs loxilb"
echo "  3. grep for patterns:"
echo "     - TCP:  L4_TRACE_PARSE.*TCP  or L4_SPAN_NEW.*TCP"
echo "     - SCTP: L4_TRACE_PARSE.*SCTP or L4_SPAN_NEW.*SCTP"
echo "     - UDP:  L4_TRACE_PARSE.*UDP  or L4_SPAN_NEW.*UDP"
echo ""
echo "📝 Example commands:"
echo "  docker logs loxilb 2>&1 | grep 'L4_TRACE_PARSE' | tail -20"
echo "  docker logs loxilb 2>&1 | grep 'L4_SPAN_NEW.*UDP' | tail -10"

