# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Development Commands

- `pnpm dev` or `npm run dev` - Start development server with hot reload
- `pnpm build` or `npm run build` - Build production app (TypeScript compilation + Vite build + Electron packaging)
- `pnpm lint` or `npm run lint` - Run ESLint with TypeScript support
- `pnpm preview` or `npm run preview` - Preview production build

## Project Architecture

This is a React + TypeScript Electron desktop application built with Vite. The project follows a modern full-stack desktop app structure:

### Core Structure

- **Frontend**: React 18 with TypeScript, React Router v7 for navigation
- **Desktop Shell**: Electron 30 with main/renderer process separation
- **Build System**: Vite with electron plugins for development and building
- **UI Framework**: Tailwind CSS v4 + shadcn/ui components (New York style)
- **Package Manager**: Uses pnpm (preferred) with lockfile

### Key Directories

- `src/` - React application code (renderer process)
    - `pages/` - Route components
    - `components/` - Reusable React components
    - `components/ui/` - shadcn/ui component library
    - `lib/` - Utilities and helpers
- `electron/` - Electron main and preload process code
- `dist/` - Built web assets
- `dist-electron/` - Built Electron code

### Architecture Patterns

- **Path Aliases**: Uses `@/` for `src/` directory imports
- **Component Library**: shadcn/ui with class-variance-authority for component variants
- **Styling**: Tailwind CSS with dark mode support, utility classes
- **Type Safety**: Strict TypeScript configuration with path mapping
- **Electron IPC**: Main process communicates with renderer via preload script

### Build & Distribution

- Electron Builder configured for cross-platform distribution (Windows NSIS, macOS DMG, Linux AppImage)
- Development uses Vite dev server with Electron integration
- Production builds compile TypeScript, bundle with Vite, then package with Electron Builder
