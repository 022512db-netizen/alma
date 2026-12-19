/**
 * The platform of a memory namespace ("platform:userId") when the chat has no
 * channel mapping to name it, from the shape of the [id:N] tag alone. The
 * Bots & Rooms Discord bots tag their messages but map no chat, and every
 * such id was filed under Telegram (Discord: 慕慕珍珍). A Discord id is a
 * snowflake of 17 digits or more; a Telegram user id is far shorter.
 */
export function memoryPlatformForId(mappedPlatform: string | undefined, id: string): string {
    if (mappedPlatform) return mappedPlatform;
    return /^\d{17,}$/.test(id) ? 'discord' : 'telegram';
}
