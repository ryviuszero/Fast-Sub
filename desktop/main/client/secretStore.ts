import { app, safeStorage } from "electron";
import { mkdir, readFile, rm, writeFile } from "node:fs/promises";
import { join } from "node:path";
import { uiError } from "./uiError";

type SecretRecord = {
  alias: string;
  providerId: string;
  encrypted: string;
  createdAt: string;
};

export function defaultSecretStorePath(): string {
  return join(app.getPath("userData"), "provider-secrets");
}

export class SafeStorageSecretStore {
  constructor(private readonly root: string) {}

  isSecure(): boolean {
    if (!safeStorage.isEncryptionAvailable()) {
      return false;
    }
    const backend = process.platform === "linux" ? safeStorage.getSelectedStorageBackend() : "";
    return backend !== "basic_text";
  }

  async save(providerId: string, alias: string, rawSecret: string): Promise<void> {
    if (!this.isSecure()) {
      throw uiError("secret_storage_unavailable", "系统凭据不可用", "当前系统安全存储不可用，未保存 API key。");
    }
    await mkdir(this.root, { recursive: true });
    const encrypted = safeStorage.encryptString(rawSecret).toString("base64");
    const record: SecretRecord = { alias, providerId, encrypted, createdAt: new Date().toISOString() };
    await writeFile(this.path(providerId, alias), JSON.stringify(record, null, 2), { mode: 0o600 });
  }

  async read(providerId: string, alias: string): Promise<string | null> {
    if (!this.isSecure()) {
      throw uiError("secret_storage_unavailable", "系统凭据不可用", "当前系统安全存储不可用。");
    }
    try {
      const raw = await readFile(this.path(providerId, alias), "utf8");
      const record = JSON.parse(raw) as SecretRecord;
      return safeStorage.decryptString(Buffer.from(record.encrypted, "base64"));
    } catch {
      return null;
    }
  }

  async delete(providerId: string, alias: string): Promise<void> {
    await rm(this.path(providerId, alias), { force: true });
  }

  private path(providerId: string, alias: string): string {
    const safe = `${providerId}--${alias}`.replace(/[^A-Za-z0-9._-]/g, "_");
    return join(this.root, `${safe}.json`);
  }
}
