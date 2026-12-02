/** The word typed to confirm deleting a monitor. */
export const DELETE_CONFIRM_WORD = 'Eliminar';

/** True when the typed text is the confirmation word, ignoring case and the
 * spaces around it. */
export function matchesDeleteConfirmation(input: string): boolean {
    return input.trim().toLowerCase() === DELETE_CONFIRM_WORD.toLowerCase();
}
