export const EncodingType = {Base64: 'base64'} as const;
export async function readAsStringAsync(_uri: string, _options?: unknown): Promise<string> {
  throw new Error('本地文件读取暂不可用，请粘贴资料正文。');
}
