export namespace main {
	
	export class Adapter {
	    name: string;
	    ipv4: string;
	    up: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Adapter(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.ipv4 = source["ipv4"];
	        this.up = source["up"];
	    }
	}
	export class AddRequest {
	    source: string;
	    dir: string;
	    files: number[];
	    start: boolean;
	    selectFiles: boolean;
	    category: string;
	
	    static createFrom(source: any = {}) {
	        return new AddRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = source["source"];
	        this.dir = source["dir"];
	        this.files = source["files"];
	        this.start = source["start"];
	        this.selectFiles = source["selectFiles"];
	        this.category = source["category"];
	    }
	}
	export class AddResult {
	    id: string;
	    name: string;
	
	    static createFrom(source: any = {}) {
	        return new AddResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	    }
	}
	export class Category {
	    name: string;
	    dir: string;
	
	    static createFrom(source: any = {}) {
	        return new Category(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.dir = source["dir"];
	    }
	}
	export class Series {
	    down: number[];
	    up: number[];
	
	    static createFrom(source: any = {}) {
	        return new Series(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.down = source["down"];
	        this.up = source["up"];
	    }
	}
	export class TrackerRow {
	    url: string;
	    err?: string;
	    peers: number;
	    seeders: number;
	    leechers: number;
	    next: number;
	
	    static createFrom(source: any = {}) {
	        return new TrackerRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.err = source["err"];
	        this.peers = source["peers"];
	        this.seeders = source["seeders"];
	        this.leechers = source["leechers"];
	        this.next = source["next"];
	    }
	}
	export class PeerRow {
	    addr: string;
	    client: string;
	    progress: number;
	    down: number;
	    up: number;
	    downloaded: number;
	    uploaded: number;
	    flags: string;
	    country: string;
	
	    static createFrom(source: any = {}) {
	        return new PeerRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.addr = source["addr"];
	        this.client = source["client"];
	        this.progress = source["progress"];
	        this.down = source["down"];
	        this.up = source["up"];
	        this.downloaded = source["downloaded"];
	        this.uploaded = source["uploaded"];
	        this.flags = source["flags"];
	        this.country = source["country"];
	    }
	}
	export class FileRow {
	    path: string;
	    size: number;
	    completed: number;
	    priority: number;
	
	    static createFrom(source: any = {}) {
	        return new FileRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.size = source["size"];
	        this.completed = source["completed"];
	        this.priority = source["priority"];
	    }
	}
	export class Info {
	    infoHash: string;
	    pieceLength: number;
	    pieces: number;
	    private: boolean;
	    comment: string;
	    createdBy: string;
	    creationDate: number;
	    hashFailures: number;
	    seedingTime: number;
	
	    static createFrom(source: any = {}) {
	        return new Info(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.infoHash = source["infoHash"];
	        this.pieceLength = source["pieceLength"];
	        this.pieces = source["pieces"];
	        this.private = source["private"];
	        this.comment = source["comment"];
	        this.createdBy = source["createdBy"];
	        this.creationDate = source["creationDate"];
	        this.hashFailures = source["hashFailures"];
	        this.seedingTime = source["seedingTime"];
	    }
	}
	export class Row {
	    id: string;
	    name: string;
	    state: string;
	    err?: string;
	    size: number;
	    done: number;
	    total: number;
	    progress: number;
	    down: number;
	    up: number;
	    eta: number;
	    peers: number;
	    knownPeers: number;
	    downloaded: number;
	    uploaded: number;
	    ratio: number;
	    addedAt: number;
	    completedAt: number;
	    saveDir: string;
	    finished: boolean;
	    hasMeta: boolean;
	    needsFiles: boolean;
	    category: string;
	
	    static createFrom(source: any = {}) {
	        return new Row(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.state = source["state"];
	        this.err = source["err"];
	        this.size = source["size"];
	        this.done = source["done"];
	        this.total = source["total"];
	        this.progress = source["progress"];
	        this.down = source["down"];
	        this.up = source["up"];
	        this.eta = source["eta"];
	        this.peers = source["peers"];
	        this.knownPeers = source["knownPeers"];
	        this.downloaded = source["downloaded"];
	        this.uploaded = source["uploaded"];
	        this.ratio = source["ratio"];
	        this.addedAt = source["addedAt"];
	        this.completedAt = source["completedAt"];
	        this.saveDir = source["saveDir"];
	        this.finished = source["finished"];
	        this.hasMeta = source["hasMeta"];
	        this.needsFiles = source["needsFiles"];
	        this.category = source["category"];
	    }
	}
	export class Details {
	    row: Row;
	    info: Info;
	    files: FileRow[];
	    peers: PeerRow[];
	    trackers: TrackerRow[];
	    pieces: number[];
	    history: Series;
	
	    static createFrom(source: any = {}) {
	        return new Details(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.row = this.convertValues(source["row"], Row);
	        this.info = this.convertValues(source["info"], Info);
	        this.files = this.convertValues(source["files"], FileRow);
	        this.peers = this.convertValues(source["peers"], PeerRow);
	        this.trackers = this.convertValues(source["trackers"], TrackerRow);
	        this.pieces = source["pieces"];
	        this.history = this.convertValues(source["history"], Series);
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
	export class Feed {
	    url: string;
	    enabled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Feed(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.enabled = source["enabled"];
	    }
	}
	export class FeedItem {
	    guid: string;
	    title: string;
	    link: string;
	    size: number;
	    published: number;
	    added: boolean;
	
	    static createFrom(source: any = {}) {
	        return new FeedItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.guid = source["guid"];
	        this.title = source["title"];
	        this.link = source["link"];
	        this.size = source["size"];
	        this.published = source["published"];
	        this.added = source["added"];
	    }
	}
	export class FeedRule {
	    name: string;
	    feed: string;
	    include: string;
	    exclude: string;
	    category: string;
	    enabled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new FeedRule(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.feed = source["feed"];
	        this.include = source["include"];
	        this.exclude = source["exclude"];
	        this.category = source["category"];
	        this.enabled = source["enabled"];
	    }
	}
	export class FeedView {
	    url: string;
	    title: string;
	    err: string;
	    checked: number;
	    items: FeedItem[];
	
	    static createFrom(source: any = {}) {
	        return new FeedView(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.title = source["title"];
	        this.err = source["err"];
	        this.checked = source["checked"];
	        this.items = this.convertValues(source["items"], FeedItem);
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
	
	export class HandlerStatus {
	    magnet: boolean;
	    torrent: boolean;
	
	    static createFrom(source: any = {}) {
	        return new HandlerStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.magnet = source["magnet"];
	        this.torrent = source["torrent"];
	    }
	}
	
	
	export class Preview {
	    source: string;
	    magnet: boolean;
	    id: string;
	    name: string;
	    size: number;
	    files: FileRow[];
	    comment: string;
	    exists: boolean;
	    dir: string;
	    start: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Preview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.source = source["source"];
	        this.magnet = source["magnet"];
	        this.id = source["id"];
	        this.name = source["name"];
	        this.size = source["size"];
	        this.files = this.convertValues(source["files"], FileRow);
	        this.comment = source["comment"];
	        this.exists = source["exists"];
	        this.dir = source["dir"];
	        this.start = source["start"];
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
	    downloadDir: string;
	    listenPort: number;
	    dht: boolean;
	    seedRatio: number;
	    seedMinutes: number;
	    closeToTray: boolean;
	    startPaused: boolean;
	    downloadLimit: number;
	    uploadLimit: number;
	    encryption: string;
	    portMapping: boolean;
	    lsd: boolean;
	    runOnStartup: boolean;
	    askFiles: boolean;
	    altDownloadLimit: number;
	    altUploadLimit: number;
	    altSpeed: boolean;
	    schedule: boolean;
	    scheduleFrom: string;
	    scheduleTo: string;
	    scheduleDays: boolean[];
	    bindAdapter: string;
	    blocklist: string;
	    peerCountry: boolean;
	    categories: Category[];
	    watchDir: string;
	    moveDoneTo: string;
	    onDoneRun: string;
	    feeds: Feed[];
	    feedRules: FeedRule[];
	    feedMinutes: number;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.downloadDir = source["downloadDir"];
	        this.listenPort = source["listenPort"];
	        this.dht = source["dht"];
	        this.seedRatio = source["seedRatio"];
	        this.seedMinutes = source["seedMinutes"];
	        this.closeToTray = source["closeToTray"];
	        this.startPaused = source["startPaused"];
	        this.downloadLimit = source["downloadLimit"];
	        this.uploadLimit = source["uploadLimit"];
	        this.encryption = source["encryption"];
	        this.portMapping = source["portMapping"];
	        this.lsd = source["lsd"];
	        this.runOnStartup = source["runOnStartup"];
	        this.askFiles = source["askFiles"];
	        this.altDownloadLimit = source["altDownloadLimit"];
	        this.altUploadLimit = source["altUploadLimit"];
	        this.altSpeed = source["altSpeed"];
	        this.schedule = source["schedule"];
	        this.scheduleFrom = source["scheduleFrom"];
	        this.scheduleTo = source["scheduleTo"];
	        this.scheduleDays = source["scheduleDays"];
	        this.bindAdapter = source["bindAdapter"];
	        this.blocklist = source["blocklist"];
	        this.peerCountry = source["peerCountry"];
	        this.categories = this.convertValues(source["categories"], Category);
	        this.watchDir = source["watchDir"];
	        this.moveDoneTo = source["moveDoneTo"];
	        this.onDoneRun = source["onDoneRun"];
	        this.feeds = this.convertValues(source["feeds"], Feed);
	        this.feedRules = this.convertValues(source["feedRules"], FeedRule);
	        this.feedMinutes = source["feedMinutes"];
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

