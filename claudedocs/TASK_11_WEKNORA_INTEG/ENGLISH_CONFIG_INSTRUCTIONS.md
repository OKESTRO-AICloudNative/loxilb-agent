# WeKnora English Configuration Guide

## ✅ Changes Made

### 1. Frontend Language Default
**File**: `frontend/src/i18n/index.ts`
- Changed default language from `zh-CN` to `en-US`
- Changed fallback language from `zh-CN` to `en-US`

### 2. Backend Configuration
**Files**:
- Created new English config: `config/config.en.yaml`
- Original Chinese config preserved: `config/config.yaml`

## 🚀 How to Use English Configuration

### Option 1: Temporary Override (Recommended for Testing)

Use environment variable to specify config file:

```bash
# Stop existing services
cd /Users/gongseoghwan/go/src/loxilb-enterprise/3rdparty/WeKnora
./scripts/local-dev.sh --stop

# Set environment variable for English config
export WEKNORA_CONFIG_PATH=/app/config/config.en.yaml

# Rebuild and run with English configuration
./scripts/local-dev.sh --all --run
```

### Option 2: Modify Docker Compose (Permanent Change)

Edit `docker-compose.yml` to use English config by default:

```bash
cd /Users/gongseoghwan/go/src/loxilb-enterprise/3rdparty/WeKnora

# Backup original docker-compose.yml
cp docker-compose.yml docker-compose.yml.backup

# Edit the app service to use English config
# Find the volumes section for 'app' service and change:
#   - ./config/config.yaml:/app/config/config.yaml:ro
# To:
#   - ./config/config.en.yaml:/app/config/config.yaml:ro
```

Then rebuild and run:

```bash
./scripts/local-dev.sh --all --run
```

### Option 3: Create Symlink (Simplest)

Replace the default config with a symlink to the English version:

```bash
cd /Users/gongseoghwan/go/src/loxilb-enterprise/3rdparty/WeKnora/config

# Backup original
mv config.yaml config.yaml.zh-CN

# Create symlink
ln -s config.en.yaml config.yaml

# Rebuild and run
cd ..
./scripts/local-dev.sh --all --run
```

## 🔄 Complete Rebuild Process

For a clean rebuild with English configuration:

```bash
cd /Users/gongseoghwan/go/src/loxilb-enterprise/3rdparty/WeKnora

# 1. Stop all services
./scripts/local-dev.sh --stop

# 2. Clean old images (optional but recommended)
./scripts/local-dev.sh --clean

# 3. Apply English configuration (choose one method above)
# Example using symlink method:
cd config
mv config.yaml config.yaml.zh-CN
ln -s config.en.yaml config.yaml
cd ..

# 4. Rebuild all components
./scripts/local-dev.sh --all --run

# 5. Monitor logs
docker-compose logs -f app
```

## 📝 What Changed

### Summary Generation
**Before**: Chinese summaries like "loxilb是一个外部负载均衡器解决方案..."
**After**: English summaries like "LoxiLB is an external load balancer solution..."

### Frontend UI
**Before**: Default language `zh-CN` (Chinese)
**After**: Default language `en-US` (English)

### All Prompts Translated
- Fallback responses
- Query rewriting prompts
- Keyword extraction
- Entity/relationship extraction
- Question generation
- Session title generation

## 🧪 Verify English Configuration

After rebuilding, test the changes:

```bash
# 1. Check WeKnora UI language
# Open: http://localhost:80
# UI should default to English

# 2. Upload a test document
curl -X POST \
  "http://localhost:80/api/v1/knowledge-bases/YOUR_KB_ID/knowledge/file" \
  -H "X-API-Key: YOUR_API_KEY" \
  -F "file=@test.md" \
  -F "metadata={}" \
  -F "enable_multimodel=true"

# 3. Monitor document processing
# Wait 10-30 seconds, then check:
curl -X GET \
  "http://localhost:80/api/v1/knowledge-bases/YOUR_KB_ID/knowledge?page=1&page_size=1" \
  -H "X-API-Key: YOUR_API_KEY" | jq '.data[0].summary'

# Summary should now be in English!
```

## ⚠️ Important Notes

### Existing Documents
Documents uploaded BEFORE this change will still have Chinese summaries. To get English summaries:
1. Delete existing knowledge base
2. Recreate with new English configuration
3. Re-upload all documents

### Configuration Location
The config file is mounted at runtime from:
- Host: `./config/config.yaml`
- Container: `/app/config/config.yaml`

Changes to config files require container restart:
```bash
docker-compose restart app
```

### Frontend Language Persistence
Users can still manually change language in the UI. The change only affects the **default** language for new users.

## 🔧 Troubleshooting

### Issue: Summaries Still in Chinese
**Solution**:
1. Verify config is loaded: `docker exec weknora-app cat /app/config/config.yaml | head -20`
2. Check it shows English prompts
3. Restart app: `docker-compose restart app`
4. Upload a NEW document to test

### Issue: UI Still Shows Chinese
**Solution**:
1. Clear browser cache and localStorage
2. Open DevTools → Application → Local Storage → Delete `locale` key
3. Refresh page

### Issue: Frontend Build Needed
If you modified `frontend/src/i18n/index.ts`, rebuild frontend:
```bash
./scripts/local-dev.sh --frontend --run
```

## 📊 Configuration Comparison

| Component | Chinese (Original) | English (New) |
|-----------|-------------------|---------------|
| Config file | `config/config.yaml` | `config/config.en.yaml` |
| Summary prompt | "你是一个精准的文章总结专家..." | "You are a precise article summarization expert..." |
| Frontend default | `zh-CN` | `en-US` |
| Fallback locale | `zh-CN` | `en-US` |

## ✅ Success Criteria

After applying changes, you should see:
1. ✅ WeKnora UI opens in English by default
2. ✅ New document summaries generated in English
3. ✅ All AI-generated content (questions, keywords) in English
4. ✅ No Chinese text in auto-generated responses

## 📞 Support

If issues persist, check:
1. Docker logs: `docker-compose logs app`
2. Config mounted correctly: `docker exec weknora-app ls -la /app/config/`
3. Frontend build: `docker-compose logs frontend`
