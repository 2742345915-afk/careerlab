import { contextBridge, ipcRenderer } from 'electron';
import type { DesktopBridge } from '@careerlab/desktop-bridge';

const bridge: DesktopBridge = {
    getRuntime: () => ipcRenderer.invoke('desktop:get-runtime'),
    pickFile: (options) => ipcRenderer.invoke('desktop:pick-file', options),
    saveFile: (file) => ipcRenderer.invoke('desktop:save-file', file),
    notify: (input) => ipcRenderer.invoke('desktop:notify', input),
    openExternal: (url) => ipcRenderer.invoke('desktop:open-external', url),
};

contextBridge.exposeInMainWorld('careerLabDesktop', bridge);
