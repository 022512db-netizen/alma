# Alma - AI Provider Management Desktop App

A desktop application built with Electron + React + TypeScript, implementing a frontend-backend separation architecture that supports configuration management of multiple LLM providers and OpenAI-compatible API forwarding.

## Project Features

- 🖥️ **Desktop Application**: Cross-platform desktop app built with Electron 30
- 🔄 **Frontend-Backend Separation**: Frontend React application + backend Express API server
- 🤖 **Multi-Provider Support**: Supports multiple AI providers including OpenAI, Anthropic, Google, etc.
- 🔌 **OpenAI Compatible API**: Provides standard OpenAI-compatible interface
- 📡 **Streaming Response**: Supports Server-Sent Events (SSE) for real-time streaming chat
- 🎨 **Modern UI**: Uses Tailwind CSS + shadcn/ui component library
- 🔧 **TypeScript**: Full-stack TypeScript support with type safety

## Tech Stack

### Frontend

- **React 18** - User interface library
- **TypeScript** - Type safety
- **React Router v7** - Routing management
- **Tailwind CSS v4** - Styling framework
- **shadcn/ui** - Component library
- **Vite** - Build tool

### Backend

- **Node.js + Express** - API server
- **Vercel AI SDK** - AI integration (to be implemented)
- **JSON File Storage** - Provider configuration persistence

### Desktop

- **Electron 30** - Desktop application framework
- **Custom Title Bar** - Cross-platform unified window experience
- **IPC Communication** - Communication between main process and renderer process

## Architecture Overview

### Overall Architecture

```
┌─────────────────┐    ┌─────────────────┐
│   React Frontend   │────│  Express Backend  │
│  (Renderer Process) │    │  (Main Process)    │
└─────────────────┘    └─────────────────┘
         │                       │
         │                       │
    HTTP Requests          AI Provider
         │                   API Calls
         │                       │
┌─────────────────┐    ┌─────────────────┐
│  Electron Main Process │    │   LLM Providers │
│   Window Management   │    │ OpenAI/Anthropic│
└─────────────────┘    └─────────────────┘
```

### API Design

#### Provider Management

- `GET /api/providers` - Get all provider configurations
- `POST /api/providers` - Create new provider
- `PUT /api/providers/:id` - Update provider configuration
- `DELETE /api/providers/:id` - Delete provider

#### OpenAI Compatible API

- `POST /api/chat/completions` - Chat completion interface (supports streaming response)
- `GET /api/models` - Get available model list

#### Others

- `GET /api/health` - Health check

## Quick Start

### Environment Requirements

- Node.js 18+
- pnpm (recommended) or npm

### Install Dependencies

```bash
pnpm install
```

### Development Mode

```bash
pnpm dev
```

### Build Application

```bash
pnpm build
```

### Publish & Auto Update

1. Export a `GITHUB_TOKEN` that has permission to publish releases to `yetone/alma`.
2. Run `pnpm publish` to package the app and upload the platform binaries via the configured Electron Forge GitHub publisher.
3. Once the release is published (not in draft state), packaged apps will ping the public Electron update service every 30 minutes and prompt users to restart when a newer version is downloaded.

The auto-update flow is only enabled for packaged builds; running `pnpm dev` continues to skip update checks.

### Code Linting

```bash
pnpm lint
```

## Usage

### 1. Configure Provider

1. Launch the application
2. Go to "Providers" page
3. Click "Add Provider" to add new AI providers
4. Fill in relevant information (name, type, API Key, model, etc.)

### 2. Start Chatting

1. Go to "Chat" page
2. Select the model to use
3. Enter a message to start the conversation

### Supported Provider Types

- **OpenAI**: Supports GPT series models
- **Anthropic**: Supports Claude series models
- **Google**: Supports Gemini series models
- **Custom**: Supports any OpenAI-compatible API

## Project Structure

```
alma/
├── electron/              # Electron main process code
│   ├── main.ts            # Main process entry
│   ├── preload.ts         # Preload script
│   └── server.ts          # Express API server
├── src/                   # React frontend code
│   ├── components/        # React components
│   ├── lib/              # Utility libraries
│   ├── pages/            # Page components
│   └── App.tsx           # Application entry
├── dist/                 # Standalone frontend build output
├── .vite/                # Electron Forge Vite build artifacts (generated)
└── out/                  # Electron Forge packages
```

## Development Roadmap

- [x] Basic architecture setup
- [x] Provider configuration management
- [x] OpenAI compatible API framework
- [x] Streaming response support
- [x] Basic chat interface
- [ ] Integrate Vercel AI SDK
- [ ] Real AI Provider integration
- [ ] Conversation history management
- [ ] Advanced configuration options
- [ ] Import/export configuration
- [ ] Multi-language support

## License

MIT License

## Recommended Development Environment

- [VSCode](https://code.visualstudio.com/) + [ESLint](https://marketplace.visualstudio.com/items?itemName=dbaeumer.vscode-eslint) + [Prettier](https://marketplace.visualstudio.com/items?itemName=esbenp.prettier-vscode)
