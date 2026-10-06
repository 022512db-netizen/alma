export const swrConfig = {
    revalidateOnFocus: false,
    revalidateOnReconnect: true,
    refreshInterval: 0,
    errorRetryCount: 3,
    errorRetryInterval: 1000,
    dedupingInterval: 2000,
};

/**
 * For lists the sidebar cannot work without (threads, projects). The default gives up
 * after three retries (~7s); when the API server came up later than that at launch the
 * list stayed empty until something re-keyed it (Discord report: empty conversation
 * list after startup, fixed only by toggling "show external chats"). Keep retrying,
 * backing off to 10s.
 */
export const persistentRetry = {
    onErrorRetry: (
        _error: unknown,
        _key: unknown,
        _config: unknown,
        revalidate: (opts: { retryCount: number }) => void,
        { retryCount }: { retryCount: number }
    ) => {
        setTimeout(() => revalidate({ retryCount }), Math.min(1000 * 2 ** Math.min(retryCount - 1, 4), 10_000));
    },
};
