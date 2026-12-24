import { fileShare } from '@kit.CoreFileKit';
import { preferences } from '@kit.ArkData';
import { common } from '@kit.AbilityKit';

// The folders the file picker granted, remembered across runs: the
// picker's permission dies with the run, persistPermission keeps the
// grant in the system's database, and activatePermission loads it again
// at startup, since the system loads none of the persisted ones itself.
const GRANT_STORE = 'mygo_folder_grants';
const GRANT_KEY = 'uris';

function policyFor(uri: string): fileShare.PolicyInfo {
  const p: fileShare.PolicyInfo = {
    uri: uri,
    operationMode: fileShare.OperationMode.READ_MODE | fileShare.OperationMode.WRITE_MODE,
  };
  return p;
}

function grantStore(ctx: common.UIAbilityContext): Promise<preferences.Preferences> {
  return preferences.getPreferences(ctx, { name: GRANT_STORE });
}

// persistFolderGrants keeps the folders the picker just granted beyond
// this run. Best effort: when it fails, the picker's temporary grant
// still covers the rest of this run, and the next pick retries.
export async function persistFolderGrants(ctx: common.UIAbilityContext, uris: string[]): Promise<void> {
  if (uris.length === 0) {
    return;
  }
  try {
    await fileShare.persistPermission(uris.map(policyFor));
    const store = await grantStore(ctx);
    const had = (await store.get(GRANT_KEY, [] as Array<string>)) as Array<string>;
    const all = had.slice();
    for (const u of uris) {
      if (!all.includes(u)) {
        all.push(u);
      }
    }
    await store.put(GRANT_KEY, all);
    await store.flush();
    console.info(`MYGOPERSIST persisted ${uris.length} folder(s), ${all.length} remembered`);
  } catch (err) {
    console.error(`MYGOPERSIST persist failed: ${JSON.stringify(err)}`);
  }
}

// activateFolderGrants loads the grants persisted in earlier runs, which
// the system keeps in its database but loads none of on its own. One at
// a time, so one stale URI doesn't lose the rest.
export async function activateFolderGrants(ctx: common.UIAbilityContext): Promise<void> {
  let uris: Array<string> = [];
  try {
    const store = await grantStore(ctx);
    uris = (await store.get(GRANT_KEY, [] as Array<string>)) as Array<string>;
  } catch (err) {
    console.error(`MYGOPERSIST read grants failed: ${JSON.stringify(err)}`);
    return;
  }
  if (uris.length === 0) {
    return;
  }
  let ok = 0;
  for (const u of uris) {
    try {
      await fileShare.activatePermission([policyFor(u)]);
      ok++;
    } catch (err) {
      console.error(`MYGOPERSIST activate failed for ${u}: ${JSON.stringify(err)}`);
    }
  }
  console.info(`MYGOPERSIST activated ${ok}/${uris.length} persisted folder grant(s)`);
}
