export namespace api {
	
	export class DriveInfo {
	    id: string;
	    owner_user_id: string;
	    owner_username?: string;
	    node_id: string;
	    node_name?: string;
	    name: string;
	    is_shared: boolean;
	    access_role?: string;
	    quota_bytes: number;
	    used_bytes: number;
	    reserved_bytes: number;
	
	    static createFrom(source: any = {}) {
	        return new DriveInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.owner_user_id = source["owner_user_id"];
	        this.owner_username = source["owner_username"];
	        this.node_id = source["node_id"];
	        this.node_name = source["node_name"];
	        this.name = source["name"];
	        this.is_shared = source["is_shared"];
	        this.access_role = source["access_role"];
	        this.quota_bytes = source["quota_bytes"];
	        this.used_bytes = source["used_bytes"];
	        this.reserved_bytes = source["reserved_bytes"];
	    }
	}
	export class FileItem {
	    id: string;
	    drive_id: string;
	    parent_id: string;
	    name: string;
	    path?: string;
	    is_dir: boolean;
	    mime_type: string;
	    size_bytes: number;
	    sha256?: string;
	    version_count: number;
	    is_starred: boolean;
	    is_trashed: boolean;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new FileItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.drive_id = source["drive_id"];
	        this.parent_id = source["parent_id"];
	        this.name = source["name"];
	        this.path = source["path"];
	        this.is_dir = source["is_dir"];
	        this.mime_type = source["mime_type"];
	        this.size_bytes = source["size_bytes"];
	        this.sha256 = source["sha256"];
	        this.version_count = source["version_count"];
	        this.is_starred = source["is_starred"];
	        this.is_trashed = source["is_trashed"];
	        this.updated_at = this.convertValues(source["updated_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class UserInfo {
	    id: string;
	    username: string;
	    email: string;
	    role: string;
	    storage_limit_gb: number;
	    storage_used_bytes: number;
	
	    static createFrom(source: any = {}) {
	        return new UserInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.username = source["username"];
	        this.email = source["email"];
	        this.role = source["role"];
	        this.storage_limit_gb = source["storage_limit_gb"];
	        this.storage_used_bytes = source["storage_used_bytes"];
	    }
	}
	export class LoginResult {
	    requires_2fa: boolean;
	    challenge_token?: string;
	    username?: string;
	    user?: UserInfo;
	    key_prefix?: string;
	
	    static createFrom(source: any = {}) {
	        return new LoginResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.requires_2fa = source["requires_2fa"];
	        this.challenge_token = source["challenge_token"];
	        this.username = source["username"];
	        this.user = this.convertValues(source["user"], UserInfo);
	        this.key_prefix = source["key_prefix"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ZipEntry {
	    name: string;
	    is_dir: boolean;
	    uncompressed_size: number;
	    compressed_size: number;
	    modified_at: string;
	
	    static createFrom(source: any = {}) {
	        return new ZipEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.is_dir = source["is_dir"];
	        this.uncompressed_size = source["uncompressed_size"];
	        this.compressed_size = source["compressed_size"];
	        this.modified_at = source["modified_at"];
	    }
	}
	export class PreviewPayload {
	    kind: string;
	    file: FileItem;
	    url?: string;
	    text?: string;
	    editable: boolean;
	    truncated?: boolean;
	    zip_entries?: ZipEntry[];
	
	    static createFrom(source: any = {}) {
	        return new PreviewPayload(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.file = this.convertValues(source["file"], FileItem);
	        this.url = source["url"];
	        this.text = source["text"];
	        this.editable = source["editable"];
	        this.truncated = source["truncated"];
	        this.zip_entries = this.convertValues(source["zip_entries"], ZipEntry);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ServerStatus {
	    initialized: boolean;
	    app_name: string;
	    mode: string;
	    version: string;
	
	    static createFrom(source: any = {}) {
	        return new ServerStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.initialized = source["initialized"];
	        this.app_name = source["app_name"];
	        this.mode = source["mode"];
	        this.version = source["version"];
	    }
	}
	

}

export namespace app {
	
	export class BootstrapState {
	    app_version: string;
	    settings: config.AppSettings;
	    accounts: storage.AccountRecord[];
	    active_account?: storage.AccountRecord;
	    sync_pairs: storage.SyncPairRecord[];
	    sync_paused: boolean;
	    transfers: storage.TransferRecord[];
	    activities: storage.SyncActivityRecord[];
	
	    static createFrom(source: any = {}) {
	        return new BootstrapState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.app_version = source["app_version"];
	        this.settings = this.convertValues(source["settings"], config.AppSettings);
	        this.accounts = this.convertValues(source["accounts"], storage.AccountRecord);
	        this.active_account = this.convertValues(source["active_account"], storage.AccountRecord);
	        this.sync_pairs = this.convertValues(source["sync_pairs"], storage.SyncPairRecord);
	        this.sync_paused = source["sync_paused"];
	        this.transfers = this.convertValues(source["transfers"], storage.TransferRecord);
	        this.activities = this.convertValues(source["activities"], storage.SyncActivityRecord);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace config {
	
	export class AppSettings {
	    theme: string;
	    download_dir: string;
	    launch_at_startup: boolean;
	    start_minimized: boolean;
	    close_to_tray: boolean;
	    notify_on_sync: boolean;
	    notify_on_transfer: boolean;
	    max_concurrent_uploads: number;
	    max_concurrent_downloads: number;
	    upload_limit_kbps: number;
	    download_limit_kbps: number;
	    log_level: string;
	
	    static createFrom(source: any = {}) {
	        return new AppSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.theme = source["theme"];
	        this.download_dir = source["download_dir"];
	        this.launch_at_startup = source["launch_at_startup"];
	        this.start_minimized = source["start_minimized"];
	        this.close_to_tray = source["close_to_tray"];
	        this.notify_on_sync = source["notify_on_sync"];
	        this.notify_on_transfer = source["notify_on_transfer"];
	        this.max_concurrent_uploads = source["max_concurrent_uploads"];
	        this.max_concurrent_downloads = source["max_concurrent_downloads"];
	        this.upload_limit_kbps = source["upload_limit_kbps"];
	        this.download_limit_kbps = source["download_limit_kbps"];
	        this.log_level = source["log_level"];
	    }
	}

}

export namespace platform {
	
	export class WebDAVDiagnostics {
	    webclient_running: boolean;
	    basic_auth_level: number;
	    supports_http: boolean;
	    summary: string;
	
	    static createFrom(source: any = {}) {
	        return new WebDAVDiagnostics(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.webclient_running = source["webclient_running"];
	        this.basic_auth_level = source["basic_auth_level"];
	        this.supports_http = source["supports_http"];
	        this.summary = source["summary"];
	    }
	}

}

export namespace storage {
	
	export class AccountRecord {
	    id: string;
	    label: string;
	    server_url: string;
	    username: string;
	    email: string;
	    role: string;
	    key_prefix: string;
	    is_active: boolean;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new AccountRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.server_url = source["server_url"];
	        this.username = source["username"];
	        this.email = source["email"];
	        this.role = source["role"];
	        this.key_prefix = source["key_prefix"];
	        this.is_active = source["is_active"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SyncActivityRecord {
	    id: string;
	    pair_id: string;
	    pair_name: string;
	    level: string;
	    message: string;
	    uploaded: number;
	    downloaded: number;
	    conflicts: number;
	    // Go type: time
	    created_at: any;
	
	    static createFrom(source: any = {}) {
	        return new SyncActivityRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.pair_id = source["pair_id"];
	        this.pair_name = source["pair_name"];
	        this.level = source["level"];
	        this.message = source["message"];
	        this.uploaded = source["uploaded"];
	        this.downloaded = source["downloaded"];
	        this.conflicts = source["conflicts"];
	        this.created_at = this.convertValues(source["created_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SyncPairRecord {
	    id: string;
	    account_id: string;
	    drive_id: string;
	    drive_name: string;
	    local_dir: string;
	    conflict_policy: string;
	    watch_mode: boolean;
	    enabled: boolean;
	    status: string;
	    last_error: string;
	    last_uploaded: number;
	    last_downloaded: number;
	    last_conflicts: number;
	    // Go type: time
	    last_sync_at?: any;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new SyncPairRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.account_id = source["account_id"];
	        this.drive_id = source["drive_id"];
	        this.drive_name = source["drive_name"];
	        this.local_dir = source["local_dir"];
	        this.conflict_policy = source["conflict_policy"];
	        this.watch_mode = source["watch_mode"];
	        this.enabled = source["enabled"];
	        this.status = source["status"];
	        this.last_error = source["last_error"];
	        this.last_uploaded = source["last_uploaded"];
	        this.last_downloaded = source["last_downloaded"];
	        this.last_conflicts = source["last_conflicts"];
	        this.last_sync_at = this.convertValues(source["last_sync_at"], null);
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class TransferRecord {
	    id: string;
	    account_id: string;
	    direction: string;
	    drive_id: string;
	    parent_id: string;
	    file_id: string;
	    file_name: string;
	    local_path: string;
	    total_bytes: number;
	    done_bytes: number;
	    speed_bps: number;
	    status: string;
	    instant_hit: boolean;
	    error_message: string;
	    // Go type: time
	    created_at: any;
	    // Go type: time
	    updated_at: any;
	
	    static createFrom(source: any = {}) {
	        return new TransferRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.account_id = source["account_id"];
	        this.direction = source["direction"];
	        this.drive_id = source["drive_id"];
	        this.parent_id = source["parent_id"];
	        this.file_id = source["file_id"];
	        this.file_name = source["file_name"];
	        this.local_path = source["local_path"];
	        this.total_bytes = source["total_bytes"];
	        this.done_bytes = source["done_bytes"];
	        this.speed_bps = source["speed_bps"];
	        this.status = source["status"];
	        this.instant_hit = source["instant_hit"];
	        this.error_message = source["error_message"];
	        this.created_at = this.convertValues(source["created_at"], null);
	        this.updated_at = this.convertValues(source["updated_at"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

