// Models sometimes embed Markdown fences inside a Rust raw string while using
// the same fence for the enclosing Rust example. Repair only the outer fence;
// keep every code byte intact for highlighting and copying.
type RustState = { rawClose:string|null; quoted:boolean; blockDepth:number };

function scanRustLine(line:string,state:RustState) {
  for(let index=0;index<line.length;) {
    if(state.rawClose!==null) {
      const close=line.indexOf(state.rawClose,index);
      if(close<0)return;
      index=close+state.rawClose.length;state.rawClose=null;continue;
    }
    const pair=line.slice(index,index+2);
    if(state.blockDepth) {
      if(pair==="/*"){state.blockDepth++;index+=2;}
      else if(pair==="*/"){state.blockDepth--;index+=2;}
      else index++;
      continue;
    }
    if(state.quoted) {
      if(line[index]==="\\")index+=2;
      else if(line[index]==='"'){state.quoted=false;index++;}
      else index++;
      continue;
    }
    if(pair==="//")return;
    if(pair==="/*"){state.blockDepth=1;index+=2;continue;}
    if(line[index]==="'") {
      const character=/^'(?:\\(?:u\{[^}]+\}|x[\da-fA-F]{2}|.)|[^'\\\r\n])'/.exec(line.slice(index));
      if(character){index+=character[0].length;continue;}
    }
    if(/[rbc]/.test(line[index]) && (index===0 || !/[\p{L}\p{N}_]/u.test(line[index-1]))) {
      const raw=/^(?:br|cr|r)(#{0,255})"/.exec(line.slice(index));
      if(raw){state.rawClose='"'+raw[1];index+=raw[0].length;continue;}
    }
    if(line[index]==='"')state.quoted=true;
    index++;
  }
}

export function normalizeCodeFences(source:string):string {
  const lines=source.split("\n");
  let block:{start:number;marker:string;length:number;rust:boolean;innerLength:number;state:RustState}|null=null;
  const finish=(end?:number)=>{
    if(!block || block.innerLength<block.length)return;
    const marker="`".repeat(block.innerLength+1);
    lines[block.start]=lines[block.start].replace(/^([ ]{0,3})`+/,(_,indent:string)=>indent+marker);
    if(end!==undefined)lines[end]=lines[end].replace(/^([ ]{0,3})`+/,(_,indent:string)=>indent+marker);
  };
  for(let index=0;index<lines.length;index++) {
    const line=lines[index];
    const fence=/^ {0,3}(`{3,}|~{3,})(.*)$/.exec(line);
    if(!block) {
      if(!fence)continue;
      const info=fence[2].trim();
      if(fence[1][0]==="`" && info.includes("`"))continue;
      block={start:index,marker:fence[1][0],length:fence[1].length,rust:fence[1][0]==="`" && /^(?:rust|rs)(?:\s|$)/i.test(info),innerLength:0,state:{rawClose:null,quoted:false,blockDepth:0}};
      continue;
    }
    const closing=fence && fence[1][0]===block.marker && fence[1].length>=block.length && !fence[2].trim();
    if(closing && (!block.rust || block.state.rawClose===null)) {
      finish(index);block=null;continue;
    }
    if(block.rust) {
      if(block.state.rawClose!==null && fence && fence[1][0]==="`")block.innerLength=Math.max(block.innerLength,fence[1].length);
      scanRustLine(line,block.state);
    }
  }
  finish();
  return lines.join("\n");
}
