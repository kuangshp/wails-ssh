export interface TransferDraft {
  sudo: boolean; direction: 'upload' | 'download'; paths: string[]; uploadDirectory: string;
  downloadPath: string; localDirectory: string; previousDirectory: string; previousWorkingPath: string; previousUploadTarget: string;
}

export function transferDraftForContext(existing: TransferDraft | undefined, currentPath: string, workingPath: string, home: string, uploadTarget = ''): TransferDraft {
  const currentDirectory = workingPath || currentPath || home || '.'
  // Follow the terminal immediately, without waiting for the file listing.
  // Keep manual destinations until the terminal actually changes directory;
  // a refresh or delayed listing must not overwrite the user's selection.
  // A submitted target stays pinned until a new terminal action or manual edit.
  if (existing) {
    if (uploadTarget) existing.uploadDirectory = uploadTarget
    else if (existing.previousUploadTarget || existing.previousWorkingPath !== currentDirectory) existing.uploadDirectory = currentDirectory
    existing.previousWorkingPath = currentDirectory
    existing.previousUploadTarget = uploadTarget
    return existing
  }
  return {
    sudo: false, direction: 'upload', paths: [], uploadDirectory: uploadTarget || currentDirectory,
    downloadPath: currentDirectory, localDirectory: '', previousDirectory: currentDirectory,
    previousWorkingPath: currentDirectory, previousUploadTarget: uploadTarget,
  }
}

export function createUploadRequest(paths: readonly string[], destination: string, sudo = false): { paths: string[]; destination: string; sudo: boolean } {
  return { paths: [...paths], destination: destination.trim(), sudo }
}
