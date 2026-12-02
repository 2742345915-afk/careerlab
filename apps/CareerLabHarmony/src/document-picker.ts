export async function getDocumentAsync(_options?: unknown): Promise<{
  canceled: boolean;
  assets: {uri: string; name: string; mimeType?: string; size?: number}[];
}> {
  throw new Error('文件选择暂不可用，请粘贴资料正文，或从 Web 上传文件后在这里查看。');
}
