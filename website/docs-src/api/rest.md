# REST API

Detailed REST API endpoint documentation.

## Chat Completions

### POST /api/chat/completions

Create a chat completion. OpenAI-compatible format.

**Request Body:**
```json
{
  "model": "OpenAI:gpt-4o",
  "messages": [
    {"role": "system", "content": "You are helpful."},
    {"role": "user", "content": "Hello!"}
  ],
  "temperature": 0.7,
  "max_tokens": 1000,
  "stream": false
}
```

**Parameters:**
| Field | Type | Required | Description |
|-------|------|----------|-------------|
| model | string | Yes | Model ID in `provider:model` format |
| messages | array | Yes | Conversation messages |
| temperature | number | No | 0-2, controls randomness |
| max_tokens | number | No | Maximum response length |
| stream | boolean | No | Enable streaming (default: false) |
| tools | array | No | Available tools |
| tool_choice | string | No | Tool selection mode |

**Response (non-streaming):**
```json
{
  "id": "chatcmpl-abc123",
  "object": "chat.completion",
  "created": 1234567890,
  "model": "gpt-4o",
  "choices": [{
    "index": 0,
    "message": {
      "role": "assistant",
      "content": "Hello! How can I help you?"
    },
    "finish_reason": "stop"
  }],
  "usage": {
    "prompt_tokens": 10,
    "completion_tokens": 8,
    "total_tokens": 18
  }
}
```

**Streaming Response:**
```
data: {"id":"chatcmpl-abc123","choices":[{"delta":{"content":"Hello"}}]}

data: {"id":"chatcmpl-abc123","choices":[{"delta":{"content":"!"}}]}

data: [DONE]
```

---

## Providers

### GET /api/providers

List all configured providers.

**Response:**
```json
{
  "providers": [
    {
      "id": "provider-uuid",
      "name": "OpenAI",
      "type": "openai",
      "baseUrl": "https://api.openai.com/v1",
      "isEnabled": true,
      "models": ["gpt-4o", "gpt-4o-mini"]
    }
  ]
}
```

### POST /api/providers

Create a new provider.

**Request Body:**
```json
{
  "name": "Custom API",
  "type": "openai-compatible",
  "baseUrl": "https://api.example.com/v1",
  "apiKey": "sk-xxx",
  "isEnabled": true
}
```

### PUT /api/providers/:id

Update provider configuration.

**Request Body:**
```json
{
  "name": "Updated Name",
  "apiKey": "new-key"
}
```

### DELETE /api/providers/:id

Delete a provider.

**Response:**
```json
{
  "success": true
}
```

### GET /api/providers/:id/models

Get available models for a provider.

**Response:**
```json
{
  "models": [
    {
      "id": "gpt-4o",
      "name": "GPT-4o",
      "contextLength": 128000
    }
  ]
}
```

---

## Threads

### GET /api/threads

List all chat threads.

**Query Parameters:**
| Param | Type | Description |
|-------|------|-------------|
| limit | number | Max results (default: 50) |
| offset | number | Pagination offset |
| search | string | Search query |

**Response:**
```json
{
  "threads": [
    {
      "id": "thread-uuid",
      "title": "Chat about AI",
      "createdAt": "2024-01-15T10:30:00Z",
      "updatedAt": "2024-01-15T11:00:00Z",
      "model": "OpenAI:gpt-4o",
      "messageCount": 12
    }
  ],
  "total": 100
}
```

### POST /api/threads

Create a new thread.

**Request Body:**
```json
{
  "title": "New Chat",
  "model": "OpenAI:gpt-4o",
  "systemPrompt": "You are helpful."
}
```

### GET /api/threads/:id

Get thread with messages.

**Response:**
```json
{
  "id": "thread-uuid",
  "title": "Chat about AI",
  "model": "OpenAI:gpt-4o",
  "systemPrompt": null,
  "createdAt": "2024-01-15T10:30:00Z",
  "messages": [
    {
      "id": "msg-uuid",
      "role": "user",
      "content": "Hello!",
      "createdAt": "2024-01-15T10:30:00Z"
    },
    {
      "id": "msg-uuid-2",
      "role": "assistant",
      "content": "Hi there!",
      "createdAt": "2024-01-15T10:30:05Z"
    }
  ]
}
```

### PUT /api/threads/:id

Update thread properties.

**Request Body:**
```json
{
  "title": "Updated Title",
  "model": "Anthropic:claude-3-5-sonnet-20241022"
}
```

### DELETE /api/threads/:id

Delete a thread and all its messages.

---

## Messages

### GET /api/threads/:threadId/messages

Get messages for a thread.

**Query Parameters:**
| Param | Type | Description |
|-------|------|-------------|
| limit | number | Max results |
| before | string | Message ID for pagination |

### POST /api/threads/:threadId/messages

Add a message to a thread.

**Request Body:**
```json
{
  "role": "user",
  "content": "Hello!"
}
```

### DELETE /api/messages/:messageId

Delete a specific message.

---

## Settings

### GET /api/settings

Get application settings.

**Response:**
```json
{
  "theme": "dark",
  "language": "en",
  "defaultModel": "OpenAI:gpt-4o",
  "streaming": true,
  "temperature": 0.7,
  "maxTokens": 4096
}
```

### PUT /api/settings

Update settings.

**Request Body:**
```json
{
  "theme": "light",
  "temperature": 0.5
}
```

### POST /api/settings/reset

Reset all settings to defaults.

---

## Models

### GET /api/models

List all available models across providers.

**Response:**
```json
{
  "models": [
    {
      "id": "OpenAI:gpt-4o",
      "provider": "OpenAI",
      "name": "GPT-4o",
      "contextLength": 128000
    },
    {
      "id": "Anthropic:claude-3-5-sonnet-20241022",
      "provider": "Anthropic",
      "name": "Claude 3.5 Sonnet",
      "contextLength": 200000
    }
  ]
}
```

---

## Health

### GET /api/health

Health check endpoint.

**Response:**
```json
{
  "status": "ok",
  "version": "1.0.0",
  "uptime": 3600
}
```

---

## Error Responses

All errors follow this format:

```json
{
  "error": {
    "message": "Provider not found",
    "type": "not_found",
    "code": "PROVIDER_NOT_FOUND"
  }
}
```

**HTTP Status Codes:**
| Code | Meaning |
|------|---------|
| 200 | Success |
| 201 | Created |
| 400 | Bad Request |
| 404 | Not Found |
| 500 | Server Error |
