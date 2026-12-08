-- Gera o JSON de um dia para o timelapse: make web-data DAY=2026-12-07
-- Cada leitura vira (segundos desde 00:00 do dia, fração percorrida do trajeto).
with bounds as (
  select (:'day'::date)::timestamp at time zone 'America/Sao_Paulo' as day_start
), readings as (
  select v.vehicle_id, v.trip_id, v.route_id, v.scheduled_start, v.position_at,
    extract(epoch from v.position_at - bounds.day_start)::int as seconds,
    round(st_linelocatepoint(rd.shape::geometry, v.location::geometry)::numeric, 5) as fraction
  from vehicle_position v
  join route_direction rd using (trip_id)
  cross join bounds
  where v.position_at >= bounds.day_start
    and v.position_at < bounds.day_start + interval '1 day'
    and st_dwithin(rd.shape, v.location, 100)
), runs as (
  select trip_id, route_id, vehicle_id,
    json_agg(json_build_array(seconds, fraction) order by position_at) as points
  from readings
  group by vehicle_id, trip_id, route_id, scheduled_start
  having count(*) >= 2
)
select json_build_object(
  'day', :'day',
  'routes', (select json_object_agg(route_id, json_build_array(short_name, long_name, color)) from route),
  'shapes', (select json_object_agg(trip_id, st_asgeojson(st_simplify(shape::geometry, 0.0001), 5)::json -> 'coordinates')
             from route_direction where shape is not null),
  'runs', (select json_agg(json_build_array(trip_id, route_id, vehicle_id, points)) from runs)
);
