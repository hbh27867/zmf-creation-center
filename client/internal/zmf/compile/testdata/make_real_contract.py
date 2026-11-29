import hashlib
import json
from pathlib import Path
import sys

ROOT = Path(__file__).resolve().parents[5]
SOURCE = ROOT / 'zmf-source-repo'
BACKEND = SOURCE / 'zmf-backend'
sys.path.insert(0, str(BACKEND))
import server as gallery_server
import wallpaper_spec as ws

hub_path = SOURCE / 'handraw-skill' / 'gallery' / 'zmf-data.js'
profile_path = SOURCE / 'evidence' / 'real-samples-20261128' / 'model_profile_v2.json'
gallery_server.HUB_DATA = str(hub_path)
hub = gallery_server.current_catalog()
contract = {
    'hub_sha256': hashlib.sha256(hub_path.read_bytes()).hexdigest(),
    'raw_source_data_hash': ws.source_data_hash(gallery_server.load_hub(raw=True)),
    'source_data_hash': ws.source_data_hash(hub),
    'pool_revision': hub['POOL_REVISION'],
    'model_profile_hash': ws.model_profile_hash(profile_path),
    'counts': {key: len(hub[key]) for key in ('STYLES', 'COLORS', 'LAYOUTS', 'SCENES', 'RECIPES')},
}
Path(__file__).with_name('real_contract.json').write_text(
    json.dumps(contract, ensure_ascii=False, indent=2) + '\n', encoding='utf-8')
print(json.dumps(contract, ensure_ascii=False))
