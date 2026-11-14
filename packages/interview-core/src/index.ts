export const LIMITS = Object.freeze({answerCharacters:8000,documentCharacters:50000,documentBytes:10*1024*1024,followUps:2,generationTimeoutMs:120000});
export const INTENTS = ['ANSWER','REPEAT','CLARIFY','HINT','REFERENCE','FEEDBACK','SKIP','PAUSE','RESUME','FINISH'] as const;
export type Intent = typeof INTENTS[number];
export function assistanceAllowed(mode: 'TRAINING'|'FORMAL', intent: Intent): boolean {
  return mode === 'TRAINING' || !['HINT','REFERENCE','FEEDBACK'].includes(intent);
}
export function roundReferenceScore(hundredths: number): number {
  if(!Number.isSafeInteger(hundredths)||hundredths<0||hundredths>10000)throw new Error('invalid score');
  return Math.floor((hundredths+50)/100);
}
