export namespace web {
	
	export class AboutInfo {
	    name: string;
	    version: string;
	    release_date?: string;
	    tagline: string;
	
	    static createFrom(source: any = {}) {
	        return new AboutInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.version = source["version"];
	        this.release_date = source["release_date"];
	        this.tagline = source["tagline"];
	    }
	}

}

