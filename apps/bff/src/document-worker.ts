import {extractDocument,DocumentError} from './document-extractor.ts';
process.once('message',async(data:any)=>{
 try{process.send!({ok:true,result:await extractDocument(data.filename,data.base64,data.policy==='KNOWLEDGE'?'KNOWLEDGE':'LOCAL_ONLY')})}
 catch(e){process.send!({ok:false,code:e instanceof DocumentError?e.code:'PARSE_FAILED',message:e instanceof DocumentError?e.message:'资料解析失败，没有保存结果。'})}
 finally{process.disconnect()}
});
