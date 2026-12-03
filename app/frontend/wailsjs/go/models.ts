export namespace main {
	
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
	export class Settings {
	    provider: string;
	    baseUrl: string;
	    model: string;
	    apiKeyConfigured: boolean;
	    includeWorktreeChanges: boolean;
	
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
	    }
	}

}

