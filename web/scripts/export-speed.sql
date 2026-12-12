-- Velocidade comercial (com paradas) por célula de ~250 m e hora, em dias úteis:
-- make web-data FROM=2026-12-08 TO=2026-12-12 (TO exclusivo).
-- Cada par de leituras seguidas do mesmo ônibus vira uma velocidade ao longo do
-- trajeto, atribuída ao ponto do meio. Início e fim da viagem ficam de fora,
-- para o tempo parado no terminal não contar como lentidão.
with bounds as (
  select (:'from'::date)::timestamp at time zone 'America/Sao_Paulo' as first_at,
    (:'to'::date)::timestamp at time zone 'America/Sao_Paulo' as last_at
), shapes as materialized (
  select trip_id, shape::geometry as geom, st_length(shape) as meters
  from route_direction
  where shape is not null
-- materialized: sem isso o Postgres calcula a fração depois da ordenação e
-- arrasta o trajeto inteiro em cada linha (10x mais lento).
), readings as materialized (
  select v.vehicle_id, v.trip_id, v.scheduled_start, v.position_at,
    st_linelocatepoint(s.geom, v.location::geometry) as fraction
  from vehicle_position v
  join shapes s using (trip_id)
  cross join bounds
  where v.position_at >= bounds.first_at
    and v.position_at < bounds.last_at
    and extract(isodow from v.position_at at time zone 'America/Sao_Paulo') <= 5
    and st_dwithin(s.geom, v.location::geometry, 0.001)
), steps as (
  select trip_id, position_at, fraction,
    lag(fraction) over run as previous_fraction,
    lag(position_at) over run as previous_at
  from readings
  window run as (partition by vehicle_id, trip_id, scheduled_start order by position_at)
), speeds as (
  select st_snaptogrid(st_lineinterpolatepoint(s.geom, (steps.fraction + steps.previous_fraction) / 2), 0.0025) as cell,
    extract(hour from steps.position_at at time zone 'America/Sao_Paulo')::int as local_hour,
    (steps.fraction - steps.previous_fraction) * s.meters
      / extract(epoch from steps.position_at - steps.previous_at) * 3.6 as kmh
  from steps
  join shapes s using (trip_id)
  where steps.previous_at is not null
    and steps.position_at - steps.previous_at between interval '15 seconds' and interval '3 minutes'
    and steps.fraction >= steps.previous_fraction
    and steps.previous_fraction > 0.03
    and steps.fraction < 0.97
), hourly as (
  select cell, local_hour,
    round(percentile_cont(0.5) within group (order by kmh)::numeric, 1) as median_kmh
  from speeds
  where kmh < 90
  group by cell, local_hour
  having count(*) >= 15
), cells as (
  select cell,
    json_agg(json_build_array(local_hour, median_kmh) order by local_hour) as hours
  from hourly
  group by cell
  having count(*) >= 6
)
select json_build_object(
  'from', :'from',
  'to', :'to',
  'cells', (select json_agg(json_build_array(round(st_x(cell)::numeric, 4), round(st_y(cell)::numeric, 4), hours)) from cells)
);
