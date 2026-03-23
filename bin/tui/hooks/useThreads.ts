/**
 * useThreads - Hook for thread management
 */
import { useState, useEffect, useCallback } from 'react';
import { api, type Thread } from '../api/client.js';

export function useThreads() {
  const [threads, setThreads] = useState<Thread[]>([]);
  const [loading, setLoading] = useState(true);

  const refresh = useCallback(async () => {
    try {
      setLoading(true);
      const result = await api.listThreads(30);
      setThreads(Array.isArray(result) ? result : []);
    } catch {
      // Silently fail
    } finally {
      setLoading(false);
    }
  }, []);

  const createThread = useCallback(async (title: string): Promise<Thread | null> => {
    try {
      const thread = await api.createThread(title);
      await refresh();
      return thread;
    } catch {
      return null;
    }
  }, [refresh]);

  const deleteThread = useCallback(async (id: string): Promise<void> => {
    try {
      await api.deleteThread(id);
      await refresh();
    } catch {
      // Silently fail
    }
  }, [refresh]);

  useEffect(() => {
    refresh();
  }, [refresh]);

  return { threads, loading, refresh, createThread, deleteThread };
}
