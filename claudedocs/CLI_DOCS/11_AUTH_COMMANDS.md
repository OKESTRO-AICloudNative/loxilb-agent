# Authentication Commands Reference

**Category:** User Authentication and Authorization  
**Command Prefix:** `set login`

---

## Command Summary

| Command | Description |
|---------|-------------|
| [`set login`](#set-login) | Authenticate user and obtain access token |
| **API Authentication** | |
| [Token-based Authentication](#token-based-authentication) | JWT token authentication |
| [OAuth Integration](#oauth-integration) | OAuth 2.0 integration |
| [API Key Authentication](#api-key-authentication) | API key management |

---

## Authentication Overview

LoxiLB Enterprise provides multiple authentication mechanisms for securing access:

### Authentication Methods

1. **Token-based Authentication**
   - JWT (JSON Web Tokens)
   - Session-based tokens
   - Time-limited access

2. **OAuth 2.0 Integration**
   - External identity providers
   - Single Sign-On (SSO)
   - Role-based access control (RBAC)

3. **API Key Authentication**
   - Long-lived API keys
   - Service-to-service authentication
   - Programmatic access

### Security Features

- **TLS/HTTPS Only** - All authentication over encrypted connections
- **Token Expiration** - Automatic token expiry and refresh
- **Role-Based Access** - Granular permission control
- **Audit Logging** - Track authentication events
- **Rate Limiting** - Prevent brute-force attacks

---

## set login

Authenticate a user and obtain an access token for API operations.

### Syntax

```bash
loxicmd set login \
  --username=<USERNAME> \
  --password=<PASSWORD> \
  [--output=<PATH>]
```

### Parameters

#### `--username=<USERNAME>`
**Description:** User login name  
**Format:** Alphanumeric string  
**Example:** `admin`, `operator`, `john.doe`

#### `--password=<PASSWORD>`
**Description:** User password  
**Format:** String (will not be echoed)  
**Security:** Use stdin or prompt for sensitive input

#### `--output=<PATH>`
**Description:** Save token to file  
**Default:** `~/.loxilb/token`  
**Format:** Plain text file containing JWT token

### Description

The `set login` command authenticates a user against the LoxiLB authentication system and returns an access token. This token is used for subsequent API calls and CLI operations.

### Token Lifecycle

1. **Authentication** - User provides credentials
2. **Token Issuance** - Server returns JWT token
3. **Token Storage** - CLI saves token locally
4. **Token Usage** - Token sent with API requests
5. **Token Expiration** - Token expires after timeout
6. **Token Refresh** - User re-authenticates

### Examples

#### Example 1: Basic Login

```bash
loxicmd set login --username=admin --password=SecurePass123!
```

**Output:**
```
Authentication successful
Token saved to: /home/user/.loxilb/token
Token expires: 2024-12-31T23:59:59Z
```

#### Example 2: Interactive Login (Secure)

```bash
# Prompt for password (won't echo)
loxicmd set login --username=admin
Password: ********

Authentication successful
```

#### Example 3: Save Token to Custom Location

```bash
loxicmd set login \
  --username=operator \
  --password=OperPass456! \
  --output=/secure/loxilb-token.txt
```

#### Example 4: Environment Variable Password

```bash
# Avoid password in command history
export LOXILB_PASSWORD="SecurePass123!"
loxicmd set login --username=admin --password="$LOXILB_PASSWORD"
```

#### Example 5: Service Account Login

```bash
# Service account for automation
loxicmd set login \
  --username=monitoring-service \
  --password="$SERVICE_ACCOUNT_PASSWORD"
```

---

## Token-Based Authentication

### Token Usage in CLI

Once authenticated, the CLI automatically uses the saved token for all operations:

```bash
# Login once
loxicmd set login --username=admin --password=SecurePass123!

# Token automatically used
loxicmd get lb
loxicmd create lb 192.168.100.10 --tcp=80:8080 --endpoints=10.0.0.1:1
loxicmd delete lb 192.168.100.10 --tcp=80
```

### Token Usage in API Calls

#### Using curl with Token

```bash
# Extract token
TOKEN=$(cat ~/.loxilb/token)

# Use in API call
curl -X GET "http://192.168.1.10:8080/config/loadbalancer/all" \
  -H "Authorization: Bearer $TOKEN"
```

#### Example: Create Load Balancer with Token

```bash
TOKEN=$(cat ~/.loxilb/token)

curl -X POST "http://192.168.1.10:8080/config/loadbalancer" \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "serviceIP": "192.168.100.10",
    "protocol": "tcp",
    "servicePort": 80,
    "backends": [
      {"endpoint": "10.0.0.1:8080", "weight": 1},
      {"endpoint": "10.0.0.2:8080", "weight": 1}
    ],
    "select": "roundrobin"
  }'
```

### Token Validation

```bash
# Check if token is valid
TOKEN=$(cat ~/.loxilb/token)

curl -X GET "http://192.168.1.10:8080/status" \
  -H "Authorization: Bearer $TOKEN"

# If token is invalid or expired, you'll receive:
# HTTP 401 Unauthorized
# {"error": "Token expired or invalid"}
```

### Token Expiration Handling

```bash
#!/bin/bash
# auto_reauth.sh - Automatic re-authentication

TOKEN_FILE="$HOME/.loxilb/token"

# Function to check if token is valid
check_token() {
  curl -s -o /dev/null -w "%{http_code}" \
    -H "Authorization: Bearer $(cat $TOKEN_FILE)" \
    http://192.168.1.10:8080/status
}

# Function to re-authenticate
reauth() {
  echo "Token expired, re-authenticating..."
  loxicmd set login --username=$LOXILB_USER --password=$LOXILB_PASSWORD
}

# Check token validity
HTTP_CODE=$(check_token)

if [ "$HTTP_CODE" == "401" ]; then
  reauth
elif [ "$HTTP_CODE" == "200" ]; then
  echo "Token is valid"
else
  echo "Unexpected response: $HTTP_CODE"
fi
```

---

## OAuth Integration

### OAuth 2.0 Configuration

LoxiLB can integrate with external OAuth 2.0 providers for enterprise authentication:

#### Supported Providers

- **Azure AD** - Microsoft Azure Active Directory
- **Okta** - Okta Identity Cloud
- **Auth0** - Auth0 Identity Platform
- **Keycloak** - Open-source Identity and Access Management
- **Google OAuth** - Google Workspace
- **GitHub OAuth** - GitHub organization authentication

### OAuth Configuration File

```yaml
# /etc/loxilb/oauth.yaml
oauth:
  enabled: true
  provider: azure-ad
  
  azure_ad:
    tenant_id: "12345678-1234-1234-1234-123456789012"
    client_id: "abcdef12-3456-7890-abcd-ef1234567890"
    client_secret: "${AZURE_CLIENT_SECRET}"
    redirect_uri: "https://loxilb.example.com/oauth/callback"
  
  scopes:
    - "openid"
    - "profile"
    - "email"
  
  role_mapping:
    admin: ["Admin", "LoxiLB-Admins"]
    operator: ["Operator", "LoxiLB-Operators"]
    viewer: ["Viewer", "LoxiLB-Viewers"]
```

### OAuth Login Flow

```bash
# Step 1: Initiate OAuth login
loxicmd set login --oauth

# Step 2: CLI opens browser to provider
# User authenticates with provider
# Provider redirects back to LoxiLB

# Step 3: Token received and saved
# Authentication successful
# Token saved to: /home/user/.loxilb/token
```

### OAuth API Integration

```bash
# Use OAuth token with API
TOKEN=$(cat ~/.loxilb/token)

curl -X GET "http://192.168.1.10:8080/config/loadbalancer/all" \
  -H "Authorization: Bearer $TOKEN"
```

---

## API Key Authentication

### Overview

API keys provide long-lived authentication for:
- Service-to-service communication
- Automation scripts
- CI/CD pipelines
- Monitoring systems

### Creating API Keys

#### Via API

```bash
# Create API key (requires admin token)
ADMIN_TOKEN=$(cat ~/.loxilb/token)

curl -X POST "http://192.168.1.10:8080/api/keys" \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "monitoring-service",
    "description": "Prometheus monitoring integration",
    "permissions": ["read:loadbalancer", "read:metrics"],
    "expiresIn": "365d"
  }'
```

**Response:**
```json
{
  "apiKey": "loxilb_ak_a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6",
  "name": "monitoring-service",
  "created": "2024-12-31T14:30:22Z",
  "expires": "2025-12-31T14:30:22Z"
}
```

### Using API Keys

```bash
# Store API key securely
API_KEY="loxilb_ak_a1b2c3d4e5f6g7h8i9j0k1l2m3n4o5p6"

# Use with API calls
curl -X GET "http://192.168.1.10:8080/config/loadbalancer/all" \
  -H "X-API-Key: $API_KEY"

# Or in CLI configuration
echo "$API_KEY" > ~/.loxilb/apikey
loxicmd --apikey-file=~/.loxilb/apikey get lb
```

### API Key Permissions

#### Permission Scopes

| Scope | Description |
|-------|-------------|
| `read:loadbalancer` | View load balancers |
| `write:loadbalancer` | Create/modify/delete load balancers |
| `read:firewall` | View firewall rules |
| `write:firewall` | Manage firewall rules |
| `read:metrics` | Access Prometheus metrics |
| `admin:all` | Full administrative access |

#### Example: Limited Permissions

```bash
# Create read-only monitoring key
curl -X POST "http://192.168.1.10:8080/api/keys" \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "monitoring-readonly",
    "permissions": ["read:loadbalancer", "read:firewall", "read:metrics"],
    "expiresIn": "365d"
  }'

# Create operator key (read/write, no delete)
curl -X POST "http://192.168.1.10:8080/api/keys" \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "operator-key",
    "permissions": ["read:*", "write:loadbalancer", "write:firewall"],
    "expiresIn": "90d"
  }'
```

### Listing API Keys

```bash
# List all API keys
curl -X GET "http://192.168.1.10:8080/api/keys" \
  -H "Authorization: Bearer $ADMIN_TOKEN"
```

**Response:**
```json
{
  "apiKeys": [
    {
      "id": "key-001",
      "name": "monitoring-service",
      "permissions": ["read:loadbalancer", "read:metrics"],
      "created": "2024-12-31T14:30:22Z",
      "expires": "2025-12-31T14:30:22Z",
      "lastUsed": "2024-12-31T18:45:10Z"
    },
    {
      "id": "key-002",
      "name": "ci-cd-pipeline",
      "permissions": ["write:loadbalancer"],
      "created": "2024-12-30T10:15:00Z",
      "expires": "2025-03-30T10:15:00Z",
      "lastUsed": "2024-12-31T12:30:05Z"
    }
  ]
}
```

### Revoking API Keys

```bash
# Revoke API key
curl -X DELETE "http://192.168.1.10:8080/api/keys/key-001" \
  -H "Authorization: Bearer $ADMIN_TOKEN"
```

---

## User Management

### Creating Users

```bash
# Create new user (admin only)
curl -X POST "http://192.168.1.10:8080/api/users" \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "username": "john.doe",
    "password": "SecurePass123!",
    "email": "john.doe@example.com",
    "role": "operator",
    "fullName": "John Doe"
  }'
```

### Listing Users

```bash
# List all users
curl -X GET "http://192.168.1.10:8080/api/users" \
  -H "Authorization: Bearer $ADMIN_TOKEN"
```

**Response:**
```json
{
  "users": [
    {
      "username": "admin",
      "email": "admin@example.com",
      "role": "admin",
      "created": "2024-01-01T00:00:00Z",
      "lastLogin": "2024-12-31T14:30:22Z"
    },
    {
      "username": "john.doe",
      "email": "john.doe@example.com",
      "role": "operator",
      "created": "2024-12-15T10:30:00Z",
      "lastLogin": "2024-12-31T09:15:00Z"
    }
  ]
}
```

### Updating User Password

```bash
# Change password
curl -X PUT "http://192.168.1.10:8080/api/users/john.doe/password" \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "newPassword": "NewSecurePass456!"
  }'
```

### Deleting Users

```bash
# Delete user
curl -X DELETE "http://192.168.1.10:8080/api/users/john.doe" \
  -H "Authorization: Bearer $ADMIN_TOKEN"
```

---

## Role-Based Access Control (RBAC)

### Default Roles

| Role | Permissions |
|------|-------------|
| **admin** | Full access to all resources and user management |
| **operator** | Read/write access to load balancers, firewall, network config |
| **viewer** | Read-only access to all resources |
| **monitor** | Read-only access to metrics and status |

### Custom Roles

```bash
# Create custom role
curl -X POST "http://192.168.1.10:8080/api/roles" \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "name": "security-admin",
    "description": "Security-focused administrator",
    "permissions": [
      "read:*",
      "write:firewall",
      "write:ipfilter",
      "write:synflood",
      "write:securityrate"
    ]
  }'
```

### Assigning Roles

```bash
# Assign role to user
curl -X PUT "http://192.168.1.10:8080/api/users/jane.smith/role" \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "role": "security-admin"
  }'
```

---

## Authentication Scripts

### Automated Login Script

```bash
#!/bin/bash
# login.sh - Automated login with credential management

set -e

# Configuration
LOXILB_HOST="${LOXILB_HOST:-192.168.1.10}"
LOXILB_PORT="${LOXILB_PORT:-8080}"
CREDENTIAL_FILE="${HOME}/.loxilb/credentials"
TOKEN_FILE="${HOME}/.loxilb/token"

# Load credentials
if [ -f "$CREDENTIAL_FILE" ]; then
  source "$CREDENTIAL_FILE"
else
  echo "ERROR: Credential file not found: $CREDENTIAL_FILE"
  exit 1
fi

# Login
echo "Authenticating to LoxiLB..."
loxicmd set login \
  --username="$LOXILB_USERNAME" \
  --password="$LOXILB_PASSWORD" \
  --output="$TOKEN_FILE"

if [ $? -eq 0 ]; then
  echo "✓ Authentication successful"
  echo "Token saved to: $TOKEN_FILE"
else
  echo "✗ Authentication failed"
  exit 1
fi
```

### Token Refresh Script

```bash
#!/bin/bash
# refresh_token.sh - Automatic token refresh

TOKEN_FILE="${HOME}/.loxilb/token"
LOXILB_HOST="${LOXILB_HOST:-192.168.1.10}"
LOXILB_PORT="${LOXILB_PORT:-8080}"

# Check if token exists
if [ ! -f "$TOKEN_FILE" ]; then
  echo "No token found, please login first"
  exit 1
fi

# Check token validity
TOKEN=$(cat "$TOKEN_FILE")
HTTP_CODE=$(curl -s -o /dev/null -w "%{http_code}" \
  -H "Authorization: Bearer $TOKEN" \
  "http://${LOXILB_HOST}:${LOXILB_PORT}/status")

if [ "$HTTP_CODE" == "401" ]; then
  echo "Token expired, re-authenticating..."
  source "${HOME}/.loxilb/credentials"
  loxicmd set login \
    --username="$LOXILB_USERNAME" \
    --password="$LOXILB_PASSWORD" \
    --output="$TOKEN_FILE"
elif [ "$HTTP_CODE" == "200" ]; then
  echo "Token is still valid"
else
  echo "Unexpected response: $HTTP_CODE"
  exit 1
fi
```

### Multi-Environment Authentication

```bash
#!/bin/bash
# multi_env_auth.sh - Manage multiple LoxiLB environments

ENVIRONMENT="${1:-production}"
CREDENTIALS_DIR="${HOME}/.loxilb/environments"

case $ENVIRONMENT in
  production)
    LOXILB_HOST="loxilb-prod.example.com"
    CREDENTIALS_FILE="${CREDENTIALS_DIR}/production.creds"
    ;;
  staging)
    LOXILB_HOST="loxilb-stage.example.com"
    CREDENTIALS_FILE="${CREDENTIALS_DIR}/staging.creds"
    ;;
  development)
    LOXILB_HOST="loxilb-dev.example.com"
    CREDENTIALS_FILE="${CREDENTIALS_DIR}/development.creds"
    ;;
  *)
    echo "Unknown environment: $ENVIRONMENT"
    exit 1
    ;;
esac

# Load credentials
source "$CREDENTIALS_FILE"

# Authenticate
loxicmd set login \
  --username="$LOXILB_USERNAME" \
  --password="$LOXILB_PASSWORD" \
  --output="${HOME}/.loxilb/token-${ENVIRONMENT}"

echo "Authenticated to $ENVIRONMENT environment"
```

---

## Security Best Practices

### 1. Secure Credential Storage

```bash
# Store credentials in secure file
mkdir -p ~/.loxilb
chmod 700 ~/.loxilb

# Create credentials file
cat > ~/.loxilb/credentials <<EOF
LOXILB_USERNAME="admin"
LOXILB_PASSWORD="SecurePass123!"
EOF

# Secure the file
chmod 600 ~/.loxilb/credentials
```

### 2. Use Environment Variables

```bash
# Set credentials in environment
export LOXILB_USERNAME="admin"
export LOXILB_PASSWORD="SecurePass123!"

# Login without exposing password in command
loxicmd set login \
  --username="$LOXILB_USERNAME" \
  --password="$LOXILB_PASSWORD"
```

### 3. Rotate Passwords Regularly

```bash
# Change password every 90 days
curl -X PUT "http://192.168.1.10:8080/api/users/admin/password" \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "currentPassword": "OldPass123!",
    "newPassword": "NewPass456!"
  }'
```

### 4. Use API Keys for Services

```bash
# Create dedicated API key for each service
# Never use user credentials in automated scripts
API_KEY="loxilb_ak_..."

# Use API key in scripts
curl -X GET "http://192.168.1.10:8080/config/loadbalancer/all" \
  -H "X-API-Key: $API_KEY"
```

### 5. Enable TLS/HTTPS

```bash
# Always use HTTPS in production
LOXILB_API_URL="https://loxilb.example.com:8443"

# Verify SSL certificates
curl --cacert /path/to/ca-cert.pem \
  -H "Authorization: Bearer $TOKEN" \
  "$LOXILB_API_URL/config/loadbalancer/all"
```

### 6. Monitor Authentication Events

```bash
# Check authentication logs
curl -X GET "http://192.168.1.10:8080/api/audit/auth" \
  -H "Authorization: Bearer $ADMIN_TOKEN"
```

---

## Troubleshooting

### Authentication Fails

```bash
# Verify credentials
loxicmd set login --username=admin --password=YourPassword

# Check for special characters
# Escape or quote password if it contains: ! $ ` " ' \

# Check API connectivity
curl -v http://192.168.1.10:8080/status
```

### Token Not Working

```bash
# Check token file exists
cat ~/.loxilb/token

# Verify token format (should be JWT)
# Format: header.payload.signature

# Test token
TOKEN=$(cat ~/.loxilb/token)
curl -X GET "http://192.168.1.10:8080/status" \
  -H "Authorization: Bearer $TOKEN" \
  -v
```

### API Key Not Recognized

```bash
# Verify API key format
# Should start with: loxilb_ak_

# Check key hasn't expired
curl -X GET "http://192.168.1.10:8080/api/keys" \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  | grep "your-key-name"

# Ensure using correct header
curl -H "X-API-Key: $API_KEY" ...  # Correct
curl -H "Authorization: Bearer $API_KEY" ...  # Wrong for API keys
```

---

## Related Commands

- [`create prometheus`](./09_SYSTEM_COMMANDS.md#create-prometheus) - API metrics access
- [`get status`](./09_SYSTEM_COMMANDS.md#get-status) - System status (requires auth)

---

## API Mapping

| CLI Command | HTTP Method | API Endpoint |
|-------------|-------------|--------------|
| `set login` | POST | `/auth/login` |
| Create user | POST | `/api/users` |
| List users | GET | `/api/users` |
| Delete user | DELETE | `/api/users/{username}` |
| Create API key | POST | `/api/keys` |
| List API keys | GET | `/api/keys` |
| Revoke API key | DELETE | `/api/keys/{key_id}` |
| Create role | POST | `/api/roles` |
| Assign role | PUT | `/api/users/{username}/role` |

---

**[← Back: Config Management](./10_CONFIG_MANAGEMENT.md)** | **[Back to Index](./00_CLI_REFERENCE_INDEX.md)** | **[Next: Troubleshooting →](./12_TROUBLESHOOTING.md)**
