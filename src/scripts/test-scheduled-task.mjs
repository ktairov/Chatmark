// Smoke-test the bundled executable without opening a window or installing a timer.
import assert from "node:assert/strict";
import { execFile } from "node:child_process";
import { promisify } from "node:util";
import { mkdtemp, mkdir, writeFile, readdir, readFile, rm } from "node:fs/promises";
import { createServer } from "node:http";
import { tmpdir } from "node:os";
import path from "node:path";
import { randomUUID } from "node:crypto";

const exec = promisify(execFile);
const testToolBudget = process.argv.includes("--tool-budget");
const testMonitor = process.argv.includes("--monitor");
const testStop = process.argv.includes("--stop");
const testMarkupFailure = process.argv.includes("--tool-markup-failure");
const testMarkupFinalize = process.argv.includes("--tool-markup-finalize");
const testMarkup = testMarkupFailure || testMarkupFinalize || process.argv.includes("--tool-markup");
const binary = path.resolve(process.argv.slice(2).find(value=>!value.startsWith("--")) || "src-tauri/target/release/bundle/macos/Chatmark.app/Contents/MacOS/chatmark");
const prompt = testToolBudget ? "Create 30 numbered text files in outputs and summarize the completed files." : "Say hello";
const directory = await mkdtemp(path.join(tmpdir(), "chatmark-task-smoke-"));
let requests = 0;
const server = createServer(async (request, response) => {
  let body = "";
  for await (const chunk of request) body += chunk;
  const payload = JSON.parse(body);
  assert.equal(payload.model, "mock-model");
  assert(payload.messages.some(message => typeof message.content==="string"&&message.content.endsWith(prompt)));
  const system = payload.messages.filter(message => message.role === "system").map(message => typeof message.content === "string" ? message.content : JSON.stringify(message.content)).join("\n");
  assert(system.includes("Current local date:"));
  assert(system.includes("Timezone:"));
  assert(system.includes("UTC offset:"));
  requests++;
  if(testMarkup){
    assert(requests<=(testMarkupFinalize?4:2),"Tool format recovery must stay bounded");
    if(testMarkupFinalize&&requests===1){
      const tool_calls=[{index:0,id:"clock",type:"function",function:{name:"get_current_datetime",arguments:"{}"}}];
      response.writeHead(200,{"Content-Type":"text/event-stream"});
      response.end(`data: ${JSON.stringify({id:"test",object:"chat.completion.chunk",created:0,model:"mock-model",choices:[{index:0,delta:{tool_calls},finish_reason:null}]})}\n\ndata: [DONE]\n\n`);
      return;
    }
    if(requests===(testMarkupFinalize?3:2))assert(system.includes("only format-correction retry"));
    if(testMarkupFinalize&&requests===4){
      assert(!payload.tools?.length);
      assert.equal(payload.messages.filter(message=>message.role==="tool").length,1);
      assert(system.includes("never invent missing facts"));
    }
    if(testMarkupFinalize?(requests===2||requests===3):(requests===1||testMarkupFailure)){
      const content="Hello from the bundled CLI.\n<|DSML|tool_calls><|DSML|invoke name=\"read_web_page\"><|DSML|parameter name=\"url\">https://example.com/news</|DSML|parameter></|DSML|invoke></|DSML|tool_calls>";
      response.writeHead(200,{"Content-Type":"text/event-stream"});
      response.end(`data: ${JSON.stringify({id:"test",object:"chat.completion.chunk",created:0,model:"mock-model",choices:[{index:0,delta:{content},finish_reason:null}]})}\n\ndata: [DONE]\n\n`);
      return;
    }
  }
  if(testStop){
    response.writeHead(200,{"Content-Type":"text/event-stream"});
    response.write(`data: ${JSON.stringify({id:"test",object:"chat.completion.chunk",created:0,model:"mock-model",choices:[{index:0,delta:{role:"assistant",content:"Hello from the bundled CLI."},finish_reason:null}]})}\n\n`);
    response.on("close",()=>response.destroy());
    return;
  }
  if(testMonitor&&requests===2){
    assert(payload.messages.some(message=>message.content?.includes("<previous-result>")));
    response.writeHead(200,{"Content-Type":"text/event-stream"});
    response.end(`data: ${JSON.stringify({id:"test",object:"chat.completion.chunk",created:0,model:"mock-model",choices:[{index:0,delta:{role:"assistant",content:"CHATMARK_NO_CHANGE"},finish_reason:null}]})}\n\ndata: ${JSON.stringify({id:"test",object:"chat.completion.chunk",created:0,model:"mock-model",choices:[{index:0,delta:{},finish_reason:"stop"}]})}\n\ndata: [DONE]\n\n`);
    return;
  }
  response.writeHead(200, { "Content-Type": "text/event-stream" });
  if(testToolBudget&&requests===1){
    assert(payload.tools.some(tool=>tool.function.name==="write_file"));
    const tool_calls=Array.from({length:30},(_,index)=>({index,id:`call-${index}`,type:"function",function:{name:"write_file",arguments:JSON.stringify({path:`file-${index}.txt`,content:`value-${index}`})}}));
    const chunks=tool_calls.map(call=>`data: ${JSON.stringify({id:"test",object:"chat.completion.chunk",created:0,model:"mock-model",choices:[{index:0,delta:{role:"assistant",tool_calls:[call]},finish_reason:null}]})}\n\n`).join("");
    response.end(`${chunks}data: ${JSON.stringify({id:"test",object:"chat.completion.chunk",created:0,model:"mock-model",choices:[{index:0,delta:{},finish_reason:"tool_calls"}]})}\n\ndata: [DONE]\n\n`);
    return;
  }
  if(testToolBudget){
    assert.equal(requests,2);
    assert(!payload.tools?.length);
    const results=payload.messages.filter(message=>message.role==="tool");
    assert.equal(results.length,30);
    for(const [index,result] of results.entries()){
      assert.equal(result.tool_call_id,`call-${index}`);
      if(index<25)assert(JSON.parse(result.content).bytes_written>0);
      else assert(result.content.includes("Tool budget exhausted"));
    }
  }
  response.end(`data: ${JSON.stringify({id:"test",object:"chat.completion.chunk",created:0,model:"mock-model",choices:[{index:0,delta:{role:"assistant",content:"Hello from the bundled CLI."},finish_reason:null}]})}\n\ndata: ${JSON.stringify({id:"test",object:"chat.completion.chunk",created:0,model:"mock-model",choices:[{index:0,delta:{},finish_reason:"stop"}]})}\n\ndata: [DONE]\n\n`);
});
try {
  await new Promise(resolve => server.listen(0, "127.0.0.1", resolve));
  const root = path.join(directory, "workspace");
  const id = randomUUID();
  const conversation = randomUUID();
  const taskDirectory = path.join(root, ".chatmark/tasks", id);
  for (const folder of [taskDirectory,path.join(root,".chatmark/assets"),path.join(root,".chatmark/archive")]) await mkdir(folder,{recursive:true});
  const timestamp = new Date().toISOString();
  // This fixture represents an existing schedule, eligible for its latest slot.
  const scheduledSince = new Date(Date.now()-7*86400000).toISOString();
  const definition={id,name:"CLI example",conversation_id:conversation,prompt,provider_id:"mock",model:"mock-model",thinking_mode:"auto",skill_ids:[],files_enabled:testToolBudget||testMarkupFinalize,web_enabled:false,result_mode:testMonitor?"monitor":"report",enabled:true,schedule:{frequency:"daily",time:"09:00",days:[]},created_at:scheduledSince,updated_at:timestamp};
  await writeFile(path.join(root,"example.md"),`---\nchatmark_version: 1\nid: ${conversation}\ntitle: CLI example\ncreated_at: '${timestamp}'\nupdated_at: '${timestamp}'\narchived: false\nencrypted: false\ndefault_provider: mock\ndefault_model: mock-model\ntasks: ${JSON.stringify([definition])}\n---\n\n<!-- chatmark:context {"include_system_prompt":true,"include_summaries":true,"excluded_message_ids":[],"skill_ids":[]} -->\n`);
  const config = path.join(directory,"settings.json");
  await writeFile(config,JSON.stringify({workspace_root:root,providers:[{id:"mock",name:"Mock",kind:"openai_compatible",base_url:`http://127.0.0.1:${server.address().port}/v1`,api_key:"test-key",local:true}]}));
  const args = ["run-task","--workspace",root,"--task",id,"--config",config,"--scheduled"];
  const executeTask=arguments_=>exec(binary,arguments_,{timeout:20000}).catch(error=>{
    if(!testMarkupFailure)throw error;
    assert.equal(error.code,1,"A failed scheduled run must exit with status 1");
    return error;
  });
  const attempt=executeTask(args);
  if(testStop){
    const deadline=Date.now()+10000;let signalled=false;
    while(Date.now()<deadline){
      try{
        const [file]=await readdir(path.join(taskDirectory,"progress"));
        const progress=JSON.parse(await readFile(path.join(taskDirectory,"progress",file),"utf8"));
        if(progress.content.includes("Hello")){await writeFile(path.join(taskDirectory,"stop.json"),JSON.stringify(progress.run_id));signalled=true;break;}
      }catch{}
      await new Promise(resolve=>setTimeout(resolve,25));
    }
    assert(signalled,"Streaming progress should be visible before stopping");
  }
  const first = JSON.parse((await attempt).stdout);
  assert.equal(first.status,testMarkupFailure?"failed":testStop?"stopped":"completed");
  if(testMarkupFailure)assert(first.error.includes("after one correction"));
  if(testMonitor){
    const file=(await readdir(root)).find(file=>file.endsWith(".md"));
    const before=await readFile(path.join(root,file),"utf8");
    const unchanged=JSON.parse((await exec(binary,args.filter(value=>value!=="--scheduled"),{timeout:20000})).stdout);
    assert.equal(unchanged.status,"unchanged");
    const after=await readFile(path.join(root,file),"utf8");
    const withoutRuns=text=>text.split("\n").filter(line=>!line.startsWith("<!-- chatmark:task-run ")).join("\n");
    assert.equal(withoutRuns(after),withoutRuns(before));
    assert.equal(after.match(/<!-- chatmark:task-run /g)?.length,2);
  }
  const repeated = JSON.parse((await executeTask(args)).stdout);
  assert.equal(repeated.id,first.id);
  assert.equal(requests,testMarkupFinalize?4:testToolBudget||testMonitor||testMarkup?2:1);
  if(testToolBudget)assert.equal((await readdir(path.join(root,".chatmark/outputs"))).length,25);
  const files = (await readdir(root)).filter(file=>file.endsWith(".md"));
  assert.equal(files.length,1);
  const markdown = await readFile(path.join(root,files[0]),"utf8");
  assert.equal(markdown.match(/<!-- chatmark:message /g)?.length,2);
  assert(markdown.includes("Hello from the bundled CLI."));
  if(testMarkup){
    assert(!markdown.includes("DSML"),"Tool protocol must not remain in the saved response");
    if(testMarkupFailure){
      assert(markdown.includes("after one correction"));
      assert(markdown.includes('"interrupted":true'));
      assert(markdown.includes('"status":"failed"'));
    }
  }
  if(testMarkupFinalize)assert(markdown.includes('"name":"get_current_datetime"'));
  assert(markdown.includes("Scheduled task: CLI example"));
  assert.equal(markdown.match(/<!-- chatmark:task-run /g)?.length,testMonitor?2:1);
  assert(markdown.includes('"task_id":'));
  assert.equal((await readdir(path.join(taskDirectory,"runtime"))).length,0);
  assert.equal((await readdir(path.join(taskDirectory,"progress"))).length,0);
  await assert.rejects(readFile(path.join(taskDirectory,"task.json")));
  if(testMonitor)console.log("Monitoring test passed: no duplicate messages, one additional run marker, temporary state cleaned.");
  if(testStop)console.log("Stop test passed: stalled stream cancelled promptly, partial output saved, no duplicate provider request.");
  if(testMarkup)console.log(testMarkupFailure?"Tool markup failure test passed: one correction, partial response and error persisted, run marked failed, duplicate launch prevented.":testMarkupFinalize?"Tool markup finalization test passed: one tool execution, bounded correction, tools disabled, completed report saved, duplicate launch prevented.":"Tool markup recovery test passed: one correction, final response saved without protocol markup.");
  console.log(testToolBudget?"Bundled CLI tool-budget test passed: 30 requested calls, 25 executions, 5 limit responses, and a completed final answer.":"Bundled CLI smoke test passed: persisted response, no duplicate calendar run, no GUI or LaunchAgent.");
} finally {
  await new Promise(resolve=>server.close(resolve));
  await rm(directory,{recursive:true,force:true});
}
