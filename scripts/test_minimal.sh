#!/bin/bash
set -euo pipefail

echo "Step 1"

test_single_request_e2e() {
    echo "Inside test_single_request_e2e"
}

main() {
    echo "Step 2: In main"
    test_single_request_e2e
    echo "Step 3: After test"
}

echo "Step 4: Calling main"
main "$@"
echo "Step 5: Script done"
