/* PulseGrid: Guangzhou Liwan - Shamian, Shangxiajiu, Yongqingfang, bounding box (south, west, north, east).
   Run this query against any public Overpass instance, save the JSON answer and give it to
   scripts/build-graph.mjs with --input. The bounding box must match data/guangzhou-liwan.seed.json "bbox".
   The waterways are the three the seed names in build.water.names: the moat of Shamian (沙基涌), the Lychee Bay
   canal (荔枝湾涌) and the Maji creek (马基涌). */
[out:json][timeout:120];
(
  way["highway"~"^(motorway|motorway_link|trunk|trunk_link|primary|primary_link|secondary|secondary_link|tertiary|tertiary_link|unclassified|residential|living_street|pedestrian|footway|cycleway|path)$"](23.1068,113.2262,23.1262,113.247);
  way["waterway"~"^(river|canal)$"]["name"~"^(沙基涌|荔枝湾涌|马基涌)$"](23.1068,113.2262,23.1262,113.247);
);
(._;>;);
out body;
