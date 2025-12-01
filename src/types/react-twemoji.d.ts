declare module 'react-twemoji' {
    type ComponentType = import('react').ComponentType<unknown>;
    type HTMLAttributes<T = HTMLElement> = import('react').HTMLAttributes<T>;
    type ReactNode = import('react').ReactNode;
    type TwemojiModule = typeof import('twemoji');
    type TwemojiParseOptions = Parameters<TwemojiModule['default']['parse']>[1];

    interface ReactTwemojiProps extends HTMLAttributes {
        children?: ReactNode;
        noWrapper?: boolean;
        options?: TwemojiParseOptions;
        tag?: keyof JSX.IntrinsicElements;
    }

    const Twemoji: ComponentType<ReactTwemojiProps>;
    export default Twemoji;
}
