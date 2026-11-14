// Acceptance processes use the real adapters with explicitly isolated services.
// Credentials arrive only through the environment and are never serialized.
export function acceptanceEnvironment() {
  const dsn=process.env.MYSQL_TEST_DSN;
  const migration=process.env.MYSQL_TEST_MIGRATION_DSN||dsn;
  const redis=process.env.REDIS_TEST_URL;
  if(!dsn||!redis)throw new Error('MYSQL_TEST_DSN and REDIS_TEST_URL are required for real MySQL/Redis acceptance.');
  const database=dsn.match(/\/([^/?]+)(?:\?|$)/)?.[1];
  const migrationDatabase=migration.match(/\/([^/?]+)(?:\?|$)/)?.[1];
  if(!database||!/(?:_test|_acceptance)$/.test(database)||migrationDatabase!==database)throw new Error('Acceptance DSNs must target the same explicitly named _test or _acceptance database.');
  let redisURL;
  try{redisURL=new URL(redis);}catch{throw new Error('REDIS_TEST_URL is invalid.');}
  if(!['redis:','rediss:'].includes(redisURL.protocol)||!/^\/[1-9]\d*$/.test(redisURL.pathname))throw new Error('REDIS_TEST_URL must select an explicit nonzero test database.');
  return {MYSQL_DSN:dsn,MYSQL_MIGRATION_DSN:migration,REDIS_URL:redis,RUN_MIGRATIONS:'true',RABBITMQ_URL:'',JUDGE_URL:'',JUDGE_TOKEN:'',JUDGE_GO_RUNTIME:'',JUDGE_JS_RUNTIME:'',OTEL_EXPORTER_OTLP_TRACES_ENDPOINT:'',BOOTSTRAP_ADMIN_EMAIL:'',COOKIE_SECURE:'false'};
}
export function safeDiagnostic(value) {
  let text=String(value);
  for(const key of ['MYSQL_TEST_DSN','MYSQL_TEST_MIGRATION_DSN','MYSQL_DSN','MYSQL_MIGRATION_DSN','REDIS_TEST_URL','REDIS_URL','MODEL_API_KEY','SERVICE_TOKEN','JUDGE_TOKEN']) {
    const secret=process.env[key];
    if(secret)text=text.split(secret).join(`[redacted ${key}]`);
  }
  return text.replace(/(redis(?:s)?:\/\/)[^\s@]+@/g,'$1[redacted]@');
}
