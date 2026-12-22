export namespace main {
	
	export class GenerateResult {
	    date: string;
	    kind: string;
	    cardId: string;
	    repo: string;
	    branch: string;
	    model: string;
	    tokensIn: number;
	    tokensOut: number;
	    elapsedMs: number;
	    generatedAt: string;
	    body: string;
	    warnings: string[];
	
	    static createFrom(source: any = {}) {
	        return new GenerateResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.date = source["date"];
	        this.kind = source["kind"];
	        this.cardId = source["cardId"];
	        this.repo = source["repo"];
	        this.branch = source["branch"];
	        this.model = source["model"];
	        this.tokensIn = source["tokensIn"];
	        this.tokensOut = source["tokensOut"];
	        this.elapsedMs = source["elapsedMs"];
	        this.generatedAt = source["generatedAt"];
	        this.body = source["body"];
	        this.warnings = source["warnings"];
	    }
	}
	export class PluginInfo {
	    id: string;
	    name: string;
	    summary: string;
	    icon: string;
	    enabled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PluginInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.summary = source["summary"];
	        this.icon = source["icon"];
	        this.enabled = source["enabled"];
	    }
	}
	export class ProxyProbe {
	    viaProxy: update.ProbeResult;
	    direct: update.ProbeResult;
	
	    static createFrom(source: any = {}) {
	        return new ProxyProbe(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.viaProxy = this.convertValues(source["viaProxy"], update.ProbeResult);
	        this.direct = this.convertValues(source["direct"], update.ProbeResult);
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
	export class SessionSourceInfo {
	    id: string;
	    name: string;
	    summary: string;
	    enabled: boolean;
	    path: string;
	    available: boolean;
	    reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new SessionSourceInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.summary = source["summary"];
	        this.enabled = source["enabled"];
	        this.path = source["path"];
	        this.available = source["available"];
	        this.reason = source["reason"];
	    }
	}

}

export namespace plugin {
	
	export class StyleState {
	    source: string;
	    content: string;
	    path: string;
	    note: string;
	
	    static createFrom(source: any = {}) {
	        return new StyleState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = source["source"];
	        this.content = source["content"];
	        this.path = source["path"];
	        this.note = source["note"];
	    }
	}

}

export namespace store {
	
	export class Card {
	    id: string;
	    path: string;
	    name: string;
	    reportDir: string;
	    branchScope: string;
	    authorEmails: string[];
	    createdAt: string;
	
	    static createFrom(source: any = {}) {
	        return new Card(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.path = source["path"];
	        this.name = source["name"];
	        this.reportDir = source["reportDir"];
	        this.branchScope = source["branchScope"];
	        this.authorEmails = source["authorEmails"];
	        this.createdAt = source["createdAt"];
	    }
	}
	export class PushRecord {
	    at: string;
	    planId: string;
	    reportDate: string;
	    reportPath: string;
	    result: string;
	    reason: string;
	    channel: string;
	
	    static createFrom(source: any = {}) {
	        return new PushRecord(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.at = source["at"];
	        this.planId = source["planId"];
	        this.reportDate = source["reportDate"];
	        this.reportPath = source["reportPath"];
	        this.result = source["result"];
	        this.reason = source["reason"];
	        this.channel = source["channel"];
	    }
	}
	export class Report {
	    date: string;
	    kind: string;
	    cardId: string;
	    repo: string;
	    branch: string;
	    model: string;
	    tokensIn: number;
	    tokensOut: number;
	    elapsedMs: number;
	    generatedAt: string;
	    body: string;
	
	    static createFrom(source: any = {}) {
	        return new Report(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.date = source["date"];
	        this.kind = source["kind"];
	        this.cardId = source["cardId"];
	        this.repo = source["repo"];
	        this.branch = source["branch"];
	        this.model = source["model"];
	        this.tokensIn = source["tokensIn"];
	        this.tokensOut = source["tokensOut"];
	        this.elapsedMs = source["elapsedMs"];
	        this.generatedAt = source["generatedAt"];
	        this.body = source["body"];
	    }
	}
	export class ScheduleRun {
	    scheduledFor: string;
	    startedAt: string;
	    finishedAt: string;
	    result: string;
	    reason: string;
	    reportPath: string;
	
	    static createFrom(source: any = {}) {
	        return new ScheduleRun(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.scheduledFor = source["scheduledFor"];
	        this.startedAt = source["startedAt"];
	        this.finishedAt = source["finishedAt"];
	        this.result = source["result"];
	        this.reason = source["reason"];
	        this.reportPath = source["reportPath"];
	    }
	}
	export class Schedule {
	    id: string;
	    cardId: string;
	    kind: string;
	    hour: number;
	    minute: number;
	    weekdays: number[];
	    enabled: boolean;
	    notify: boolean;
	    lastRun?: ScheduleRun;
	    createdAt: string;
	    updatedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new Schedule(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.cardId = source["cardId"];
	        this.kind = source["kind"];
	        this.hour = source["hour"];
	        this.minute = source["minute"];
	        this.weekdays = source["weekdays"];
	        this.enabled = source["enabled"];
	        this.notify = source["notify"];
	        this.lastRun = this.convertValues(source["lastRun"], ScheduleRun);
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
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
	
	export class Settings {
	    provider: string;
	    baseUrl: string;
	    model: string;
	    apiKeyConfigured: boolean;
	    includeWorktreeChanges: boolean;
	    closeAction: string;
	    proxyMode: string;
	    proxyUrl: string;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.baseUrl = source["baseUrl"];
	        this.model = source["model"];
	        this.apiKeyConfigured = source["apiKeyConfigured"];
	        this.includeWorktreeChanges = source["includeWorktreeChanges"];
	        this.closeAction = source["closeAction"];
	        this.proxyMode = source["proxyMode"];
	        this.proxyUrl = source["proxyUrl"];
	    }
	}

}

export namespace update {
	
	export class Info {
	    current: string;
	    latest: string;
	    hasUpdate: boolean;
	    notes: string;
	    downloadUrl: string;
	    assetApiUrl: string;
	    digest: string;
	
	    static createFrom(source: any = {}) {
	        return new Info(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.current = source["current"];
	        this.latest = source["latest"];
	        this.hasUpdate = source["hasUpdate"];
	        this.notes = source["notes"];
	        this.downloadUrl = source["downloadUrl"];
	        this.assetApiUrl = source["assetApiUrl"];
	        this.digest = source["digest"];
	    }
	}
	export class ProbeResult {
	    ok: boolean;
	    ms: number;
	    err: string;
	
	    static createFrom(source: any = {}) {
	        return new ProbeResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.ms = source["ms"];
	        this.err = source["err"];
	    }
	}

}

