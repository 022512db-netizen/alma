'use client';

import { createContext, useContext } from 'react';

// Context to pass streaming state to code blocks without changing components prop
export const StreamingContext = createContext<boolean>(false);
export const useStreamingContext = () => useContext(StreamingContext);
