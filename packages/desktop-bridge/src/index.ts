/// <reference lib="dom" />

export interface DesktopFile {
    name: string;
    mime: string;
    bytes: Uint8Array;
}

export interface DesktopRuntime {
    platform: 'desktop';
    apiBaseURL: string;
    version: string;
}

export interface DesktopBridge {
    getRuntime(): Promise<DesktopRuntime>;
    pickFile(options?: { extensions?: string[] }): Promise<DesktopFile | null>;
    saveFile(file: { name: string; bytes: Uint8Array }): Promise<{ saved: boolean; path?: string }>;
    notify(input: { title: string; body: string }): Promise<void>;
    openExternal(url: string): Promise<void>;
}

declare global {
    interface Window { careerLabDesktop?: DesktopBridge; }
}

export const isDesktop = (): boolean => typeof window !== 'undefined' && window.careerLabDesktop !== undefined;
export const desktopBridge = (): DesktopBridge => {
    if (!window.careerLabDesktop) throw new Error('DESKTOP_BRIDGE_UNAVAILABLE');
    return window.careerLabDesktop;
};
