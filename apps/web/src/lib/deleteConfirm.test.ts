import { describe, expect, it } from 'vitest';
import { matchesDeleteConfirmation } from './deleteConfirm';

describe('matchesDeleteConfirmation', () => {
    it('accepts the word in any case', () => {
        expect(matchesDeleteConfirmation('Eliminar')).toBe(true);
        expect(matchesDeleteConfirmation('eliminar')).toBe(true);
        expect(matchesDeleteConfirmation('ELIMINAR')).toBe(true);
    });

    it('ignores the spaces around it', () => {
        expect(matchesDeleteConfirmation('  Eliminar \t')).toBe(true);
    });

    it('rejects anything else', () => {
        expect(matchesDeleteConfirmation('')).toBe(false);
        expect(matchesDeleteConfirmation('   ')).toBe(false);
        expect(matchesDeleteConfirmation('Elimina')).toBe(false);
        expect(matchesDeleteConfirmation('Eliminar ya')).toBe(false);
        expect(matchesDeleteConfirmation('Elim inar')).toBe(false);
    });
});
