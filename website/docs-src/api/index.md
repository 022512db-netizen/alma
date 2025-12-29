# API Reference

Alma provides a local API server for integration with other applications.

## Overview

The API server runs on `localhost:23001` and provides:

- **REST API**: HTTP endpoints for CRUD operations
- **WebSocket**: Real-time streaming and synchronization
- **OpenAI Compatible**: Drop-in replacement for OpenAI API

## OpenAI Compatibility

Alma's API is compatible with the OpenAI API format. Applications that work with OpenAI can connect to Alma by changing the base URL:

```bash
# Instead of https://api.openai.com/v1
curl http://localhost:23001/api/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "OpenAI:gpt-4o",
    "messages": [{"role": "user", "content": "Hello!"}]
  }'
```

## Authentication

The local API does not require authentication by default. For security, the API only accepts connections from `localhost`.

## Model Format

Models are referenced using the `providerId:modelId` format:

```
OpenAI:gpt-4o
Anthropic:claude-3-5-sonnet-20241022
Google:gemini-pro
Custom:my-local-model
```

## Base URL

```
http://localhost:23001/api
```

## Content Types

All requests should use:
```
Content-Type: application/json
```

Streaming responses use:
```
Content-Type: text/event-stream
```

## Error Handling

Errors return JSON with this structure:

```json
{
  "error": {
    "message": "Error description",
    "type": "error_type",
    "code": "error_code"
  }
}
```

## Rate Limits

The local API has no rate limits. However, upstream providers may have their own limits.

## Endpoints

### Chat Completions
- `POST /api/chat/completions` - OpenAI-compatible chat

### Providers
- `GET /api/providers` - List providers
- `POST /api/providers` - Add provider
- `PUT /api/providers/:id` - Update provider
- `DELETE /api/providers/:id` - Remove provider

### Threads
- `GET /api/threads` - List threads
- `POST /api/threads` - Create thread
- `GET /api/threads/:id` - Get thread
- `PUT /api/threads/:id` - Update thread
- `DELETE /api/threads/:id` - Delete thread

### Messages
- `GET /api/threads/:id/messages` - Get messages
- `POST /api/threads/:id/messages` - Add message
- `DELETE /api/messages/:id` - Delete message

### Settings
- `GET /api/settings` - Get settings
- `PUT /api/settings` - Update settings

### Models
- `GET /api/models` - List all available models

See [REST API](/api/rest) for detailed endpoint documentation.

## WebSocket

Real-time features use WebSocket connections:

- `/ws/threads` - Thread updates and streaming
- `/ws/settings` - Settings synchronization
- `/ws/providers` - Provider changes

See [WebSocket](/api/websocket) for protocol details.

## SDKs & Libraries

Since Alma uses OpenAI-compatible format, you can use official OpenAI SDKs:

### Python
```python
from openai import OpenAI

client = OpenAI(
    base_url="http://localhost:23001/api",
    api_key="not-needed"  # local API
)

response = client.chat.completions.create(
    model="OpenAI:gpt-4o",
    messages=[{"role": "user", "content": "Hello!"}]
)
```

### Node.js
```javascript
import OpenAI from 'openai';

const client = new OpenAI({
    baseURL: 'http://localhost:23001/api',
    apiKey: 'not-needed'
});

const response = await client.chat.completions.create({
    model: 'OpenAI:gpt-4o',
    messages: [{ role: 'user', content: 'Hello!' }]
});
```

### cURL
```bash
curl http://localhost:23001/api/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "Anthropic:claude-3-5-sonnet-20241022",
    "messages": [{"role": "user", "content": "Hello!"}],
    "stream": true
  }'
```
