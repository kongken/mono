/* PulseGrid: Shanghai Bund - Suzhou Creek - People's Square, bounding box (south, west, north, east).
   Run this query against any public Overpass instance, save the JSON answer and give it to
   scripts/build-graph.mjs with --input. The bounding box must match data/pois.seed.json "bbox". */
[out:json][timeout:120];
(
  way["highway"~"^(motorway|motorway_link|trunk|trunk_link|primary|primary_link|secondary|secondary_link|tertiary|tertiary_link|unclassified|residential|living_street|pedestrian|footway|cycleway|path)$"](31.226,121.468,31.249,121.497);
  way["waterway"~"^(river|canal)$"]["name"~"^(苏州河|黄浦江)$"](31.226,121.468,31.249,121.497);
);
(._;>;);
out body;
