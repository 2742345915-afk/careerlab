import type { ChatOpenAI } from '@langchain/openai';

// Avoid LangChain's first-use tokenizer download in locked-down deployments.
// Provider-reported usage remains the persisted source of truth.
export function withLocalTokenEstimator<T extends ChatOpenAI>(model: T): T {
  const value = model as T & { getNumTokens(content: unknown): Promise<number> };
  const count = async (content: unknown) => {
    const text = typeof content === 'string'
      ? content
      : Array.isArray(content)
        ? content.map(item => typeof item === 'string' ? item : typeof item === 'object' && item !== null && 'text' in item && typeof item.text === 'string' ? item.text : '').join('')
        : JSON.stringify(content ?? '');
    return Math.ceil(text.length / 4);
  };
  value.getNumTokens = count;
  // ChatOpenAI delegates to a separate completions instance, and withConfig
  // clones both. Reapply the estimator to each clone used by structured output.
  const internal = model as T & { completions?: { getNumTokens(content: unknown): Promise<number> } };
  if (internal.completions) internal.completions.getNumTokens = count;
  const configure = model.withConfig.bind(model);
  model.withConfig = ((config: Parameters<T['withConfig']>[0]) => withLocalTokenEstimator(configure(config) as ChatOpenAI)) as T['withConfig'];
  return model;
}
